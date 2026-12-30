package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// VerifyDocuments reads at most limit issued documents after the
// verification cursor and reports whether the batch is the last one.
//
// During the affected pass, it reads pages of the first nodes in the
// affected set.
//
//   - A limit of 8 permits at most 8 documents.
func (s *SearchAccessRolloutStore) VerifyDocuments(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	limit int,
) ([]searchdomain.RolloutDocument, bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.verify_documents")(&operationErr)
	documents, done, operationErr := s.verifyDocuments(ctx, work, read, limit)

	return documents, done, operationErr
}

// decodeRolloutDocument decodes one issued key and its document ID. The
// node is the third tuple element: (family, org, node, revision, ordinal,
// projection).
func decodeRolloutDocument(
	ctx context.Context,
	item fdb.KeyValue,
) (searchdomain.RolloutDocument, error) {
	document, err := decodeIssuedDocument(ctx, item)
	if err != nil {
		return searchdomain.RolloutDocument{}, err
	}

	values, err := tuple.Unpack(stripPrefix(item.Key))
	if err != nil {
		return searchdomain.RolloutDocument{}, searchReadFailure(ctx, "unpack issued key", err)
	}

	nodeText, isText := values[2].(string)
	nodeID, parseErr := uuid.Parse(nodeText)
	if !isText || parseErr != nil {
		return searchdomain.RolloutDocument{}, searchReadFailure(
			ctx,
			"decode issued node",
			errIssuedKeyHasNoNodeIdentifier,
		)
	}

	return searchdomain.RolloutDocument{NodeID: nodeID, Document: document}, nil
}

func (s *SearchAccessRolloutStore) verifyDocuments(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.AccessRollout,
	limit int,
) ([]searchdomain.RolloutDocument, bool, error) {
	var documents []searchdomain.RolloutDocument
	var done bool
	var err error
	if limit < 1 || limit > maxSearchDocumentBatch {
		return nil, false, searchStorageError(
			ctx,
			"search.rollout.limit_invalid",
			"validate verification batch",
			uuid.Nil,
			fmt.Errorf("%w %d", errLimitMustBeBetween1And, maxSearchDocumentBatch),
		)
	}

	if read.AffectedPass {
		return s.affectedDocuments(ctx, work, read, limit)
	}

	keyRange, err := fdb.PrefixRange(searchIssuedOrgPrefix(work.OrgID))
	if err != nil {
		return nil, false, searchStorageError(
			ctx,
			"search.rollout.range_failed",
			"create verification range",
			uuid.Nil,
			err,
		)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if read.VerifyCursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(read.VerifyCursor)
		if decodeErr != nil {
			return nil, false, searchStorageError(
				ctx,
				"search.rollout.cursor_invalid",
				"decode verification cursor",
				uuid.Nil,
				decodeErr,
			)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	var items []fdb.KeyValue
	err = transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			items, readErr = tr.GetRange(
				fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)},
				fdb.RangeOptions{Limit: limit + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(
					ctx,
					"read issued documents of authority "+work.OrgID.String(),
					readErr,
				)
			}

			return nil
		},
	)
	if err != nil {
		return nil, false, searchStorageError(
			ctx,
			"search.rollout.documents_failed",
			"read verification documents",
			uuid.Nil,
			err,
		)
	}

	done = len(items) <= limit

	documents = make([]searchdomain.RolloutDocument, 0, min(len(items), limit))
	for _, item := range items[:min(len(items), limit)] {
		document, decodeErr := decodeRolloutDocument(ctx, item)
		if decodeErr != nil {
			return nil, false, searchStorageError(
				ctx,
				"search.rollout.document_invalid",
				"decode verification document",
				uuid.Nil,
				decodeErr,
			)
		}

		documents = append(documents, document)
	}

	return documents, done, nil
}
