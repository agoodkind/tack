package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompleteRefresh finishes content work after the worker refreshes the
// claimed index, and schedules retirement of every older revision.
//
// It clears the node's exclusion. A replacement copy finishes without
// scheduling retirement. Live work schedules cleanup for older revisions.
//
//   - A completed refresh can finish the content claim.
func (s *SearchWorkStore) CompleteRefresh(ctx context.Context, work searchdomain.Work) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.complete_refresh")(&operationErr)
	operationErr = s.completeRefresh(ctx, work)

	return operationErr
}

func (s *SearchWorkStore) completeRefresh(ctx context.Context, work searchdomain.Work) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			progress, err := s.readProgress(ctx, transaction, work.Class, record)
			if err != nil {
				return err
			}

			if progress.Phase != string(searchdomain.PhaseRefresh) {
				return searchdomain.ErrWorkChanged
			}

			restarted, err := restartObsoleteProjection(
				ctx,
				transaction,
				s.clock.Now(),
				work,
				progress.Projection,
			)
			if err != nil || restarted {
				return err
			}

			if err := promotePropertyWarnings(
				ctx,
				transaction,
				work,
				record.Revision,
				progress.Projection,
			); err != nil {
				return err
			}

			clearSearchWork(transaction, work, record)
			transaction.Clear(fdb.Key(searchExclusionKey(work.OrgID, work.NodeID)))
			if work.Class == searchdomain.WorkClassCopy {
				return nil
			}

			cleanup := record
			cleanup.Deleted = false
			cleanup.EnqueuedAt = s.clock.Now().UTC()
			pending, found, err := readSearchWork(
				ctx,
				transaction,
				searchdomain.WorkClassCleanup,
				work.OrgID,
				work.NodeID,
			)
			if err != nil {
				return err
			}

			var previous *searchWorkRecord
			if found {
				previous = &pending
			}

			return writeSearchWork(
				ctx,
				transaction,
				searchdomain.WorkClassCleanup,
				cleanup,
				previous,
			)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.refresh_checkpoint_failed",
			"complete refreshed search work",
			work.NodeID,
			err,
		)
	}

	return nil
}
