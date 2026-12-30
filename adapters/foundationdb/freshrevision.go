package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// Restart schedules a new content revision when the projected text changed
// under a continuation cursor.
//
// The old cursor identifies a different revision.
//
//   - A changed projection can start another revision.
func (s *SearchWorkStore) Restart(ctx context.Context, work searchdomain.Work) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.restart")(&operationErr)
	operationErr = s.restart(ctx, work)

	return operationErr
}

// Yield releases a claim while leaving its durable work and checkpoint
// pending.
//
// A later claim can continue from that checkpoint.
//
//   - The next worker can resume at the saved checkpoint.
func (s *SearchWorkStore) Yield(ctx context.Context, work searchdomain.Work) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.yield")(&operationErr)
	operationErr = s.yield(ctx, work)

	return operationErr
}

func (s *SearchWorkStore) restart(ctx context.Context, work searchdomain.Work) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if _, err := s.verifyClaim(ctx, transaction, work); err != nil {
				return err
			}

			transaction.Clear(
				fdb.Key(
					searchClaimKey(
						string(work.Class),
						searchBucket(work.OrgID, work.NodeID),
						work.OrgID,
						work.NodeID,
					),
				),
			)
			_, scheduleErr := scheduleSearchChange(
				ctx,
				transaction,
				s.clock.Now(),
				work.OrgID,
				work.NodeID,
				searchChangeContent,
			)

			return scheduleErr
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.restart_failed",
			"restart changed search content",
			work.NodeID,
			err,
		)
	}

	return nil
}

func (s *SearchWorkStore) yield(ctx context.Context, work searchdomain.Work) error {
	err := transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			if _, err := s.verifyClaim(ctx, tr, work); err != nil {
				return err
			}

			tr.Clear(
				fdb.Key(
					searchClaimKey(
						string(work.Class),
						searchBucket(work.OrgID, work.NodeID),
						work.OrgID,
						work.NodeID,
					),
				),
			)

			return nil
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.yield_failed",
			"yield search work claim",
			work.NodeID,
			err,
		)
	}

	return nil
}
