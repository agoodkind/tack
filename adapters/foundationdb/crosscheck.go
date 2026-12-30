package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// VerifyRebuildDocuments reads one page of at most limit issued documents
// after the verification cursor.
//
// The page spans every organization, and the limit applies to the whole
// page. It returns the documents of the current revision of each node with
// the write versions of its authority.
//
//   - A limit of 8 permits at most 8 documents.
func (s *SearchRebuildStore) VerifyRebuildDocuments(
	ctx context.Context,
	_ searchdomain.Work,
	read searchdomain.Rebuild,
	limit int,
) (searchdomain.RebuildBatch, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.verify_documents")(&operationErr)
	batch, operationErr := s.verifyRebuildDocuments(ctx, read, limit)

	return batch, operationErr
}

func readIssuedPage(
	ctx context.Context,
	transaction fdb.Transaction,
	cursor string,
	limit int,
) ([]fdb.KeyValue, error) {
	keyRange, err := fdb.PrefixRange(searchIssuedFamilyPrefix())
	if err != nil {
		return nil, searchReadFailure(ctx, "create issued document range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return nil, searchReadFailure(ctx, "decode verification cursor", decodeErr)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	items, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: limit + 1},
	).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(ctx, "read issued document page", err)
	}

	return items, nil
}

func (s *SearchRebuildStore) verifyRebuildDocuments(
	ctx context.Context,
	read searchdomain.Rebuild,
	limit int,
) (searchdomain.RebuildBatch, error) {
	var batch searchdomain.RebuildBatch
	var err error
	if limit < 1 || limit > maxSearchDocumentBatch {
		return batch, searchStorageError(
			ctx,
			"search.rebuild.limit_invalid",
			"validate verification batch",
			uuid.Nil,
			fmt.Errorf("%w %d", errLimitMustBeBetween1And, maxSearchDocumentBatch),
		)
	}

	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			items, readErr := readIssuedPage(ctx, transaction, read.VerifyCursor, limit)
			if readErr != nil {
				return readErr
			}

			batch = searchdomain.RebuildBatch{
				Documents:  make([]searchdomain.RebuildDocument, 0, limit),
				NextCursor: "",
				Done:       len(items) <= limit,
			}
			examined := items[:min(len(items), limit)]
			versions := make(map[uuid.UUID][]string)

			for _, item := range examined {
				document, current, decodeErr := currentRebuildDocument(
					ctx,
					transaction,
					item,
					versions,
				)
				if decodeErr != nil {
					return decodeErr
				}

				if current {
					batch.Documents = append(batch.Documents, document)
				}
			}

			if !batch.Done {
				batch.NextCursor = base64.RawURLEncoding.EncodeToString(
					examined[len(examined)-1].Key,
				)
			}

			return nil
		},
	)
	if err != nil {
		return batch, searchStorageError(
			ctx,
			"search.rebuild.verify_read_failed",
			"read replacement verification documents",
			uuid.Nil,
			err,
		)
	}

	return batch, nil
}
