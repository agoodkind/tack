package foundationdb

import (
	"context"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// maxSearchDocumentBatch limits the issued IDs read by one access or
// cleanup slice.
const maxSearchDocumentBatch = 100

// Documents reads at most limit issued documents for work.
//
// Cleanup reads every revision older than the work revision, or every
// revision of a deleted node. Access reads every issued document of the
// node after the checkpointed document, including documents of older
// revisions. Access work updates every issued revision. Cleanup later
// retires the older revisions.
//
//   - A limit of 4 permits at most 4 documents.
func (s *SearchWorkStore) Documents(
	ctx context.Context,
	work search.Work,
	limit int,
) (search.DocumentBatch, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.documents")(&operationErr)
	batch, operationErr := s.documents(ctx, work, limit)

	return batch, operationErr
}

func (s *SearchWorkStore) documents(
	ctx context.Context,
	work search.Work,
	limit int,
) (search.DocumentBatch, error) {
	var batch search.DocumentBatch
	var err error
	if limit < 1 || limit > maxSearchDocumentBatch {
		return batch, searchStorageError(
			ctx,
			"search.documents.limit_invalid",
			"validate document batch limit",
			work.NodeID,
			fmt.Errorf("%w %d", errLimitMustBeBetween1And, maxSearchDocumentBatch),
		)
	}

	selection, err := issuedDocumentRange(ctx, work)
	if err != nil {
		return batch, searchStorageError(
			ctx,
			"search.documents.range_failed",
			"select issued documents",
			work.NodeID,
			err,
		)
	}

	var items []fdb.KeyValue
	err = transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			items, readErr = tr.GetRange(
				selection,
				fdb.RangeOptions{Limit: limit + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read issued documents", readErr)
			}

			return nil
		},
	)
	if err != nil {
		return batch, searchStorageError(
			ctx,
			"search.documents.read_failed",
			"read issued documents",
			work.NodeID,
			err,
		)
	}

	batch = search.DocumentBatch{
		Documents: make([]search.IssuedDocument, 0, min(len(items), limit)),
		Done:      len(items) <= limit,
	}
	for index, item := range items {
		if index == limit {
			break
		}

		document, decodeErr := decodeIssuedDocument(ctx, item)
		if decodeErr != nil {
			return search.DocumentBatch{}, searchStorageError(
				ctx,
				"search.documents.decode_failed",
				"decode issued document",
				work.NodeID,
				decodeErr,
			)
		}

		batch.Documents = append(batch.Documents, document)
	}

	return batch, nil
}
