package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompleteRetirement clears the issued ID of each document that OpenSearch
// retired.
//
// The final batch finishes the cleanup. For a deleted node without pending
// access work, the final batch also clears every remaining search key of
// the node.
//
//   - A retired document loses its issued ID.
func (s *SearchWorkStore) CompleteRetirement(
	ctx context.Context,
	work search.Work,
	accepted []search.IssuedDocument,
	done bool,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.complete_retirement")(&operationErr)
	operationErr = s.completeRetirement(ctx, work, accepted, done)

	return operationErr
}

func (s *SearchWorkStore) completeRetirement(
	ctx context.Context,
	work search.Work,
	accepted []search.IssuedDocument,
	done bool,
) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			for _, document := range accepted {
				transaction.Clear(
					fdb.Key(
						searchIssuedKey(
							work.OrgID,
							work.NodeID,
							document.Revision,
							document.Ordinal,
							document.Projection,
						),
					),
				)
			}

			if len(accepted) > 0 {
				now := s.clock.Now()

				for _, index := range []string{work.Target, work.Mirror} {
					if err := recordRetiredSince(ctx, transaction, index, now); err != nil {
						return err
					}
				}
			}

			if !done {
				return nil
			}

			if record.Deleted {
				return finishDeletedClass(ctx, transaction, work, record)
			}

			clearSearchWork(transaction, work, record)

			return nil
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.retirement.checkpoint_failed",
			"checkpoint retired documents",
			work.NodeID,
			err,
		)
	}

	return nil
}
