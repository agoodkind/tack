package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// BeginAccess records the compiled access of one access work item before
// any page update.
//
// When access differs, BeginAccess calls recordCompiledAccess to skip or
// schedule page rewrites. If tracking confirms that every issued page
// stores the access, it marks only dependents pending and starts the
// dependents phase. Otherwise, it marks every current page and dependent
// pending and restarts the pages phase at the first issued document. When
// pages are pending, the pages phase continues at the checkpoint. When only
// dependents are pending, the dependents phase starts. When neither phase
// is pending, the work finishes.
//
//   - One claim can record access before the first page update.
func (s *SearchWorkStore) BeginAccess(
	ctx context.Context,
	work searchdomain.Work,
	compiled node.SearchAccess,
) (searchdomain.AccessPlan, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.begin_access")(&operationErr)
	plan, operationErr := s.beginAccess(ctx, work, compiled)

	return plan, operationErr
}

// CompleteAccess checkpoints the accepted prefix of one access-only batch.
//
// After the last page it clears the pending-pages mark. Pending dependents
// then start the dependents phase. Otherwise the work finishes.
//
//   - A partial batch advances only the accepted prefix.
func (s *SearchWorkStore) CompleteAccess(
	ctx context.Context,
	work searchdomain.Work,
	checkpoint searchdomain.AccessCheckpoint,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.complete_access")(&operationErr)
	operationErr = s.completeAccess(ctx, work, checkpoint)

	return operationErr
}

func (s *SearchWorkStore) beginAccess(
	ctx context.Context,
	work searchdomain.Work,
	compiled node.SearchAccess,
) (searchdomain.AccessPlan, error) {
	var plan searchdomain.AccessPlan
	var err error
	plan = searchdomain.AccessPlan{Work: work, Finished: false}
	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			state, err := accessRecordFor(ctx, transaction, work.OrgID, work.NodeID)
			if err != nil {
				return err
			}

			next := work
			switch {
			case !sameAccess(state.Access, compiled):
				next, err = recordCompiledAccess(ctx, transaction, work, state, compiled)
				if err != nil {
					return err
				}
			case state.PagesPending:
				return nil
			case state.DependentsPending:
				next.Phase, next.Cursor = searchdomain.PhaseDependents, ""
			default:
				clearSearchWork(transaction, work, record)
				plan = searchdomain.AccessPlan{Work: work, Finished: true}

				return nil
			}

			plan = searchdomain.AccessPlan{Work: next, Finished: false}

			return writeAccessProgress(ctx, transaction, next, record)
		},
	)
	if err != nil {
		return searchdomain.AccessPlan{
			Work:     work,
			Finished: false,
		}, searchStorageError(
			ctx,
			"search.access.begin_failed",
			"record compiled access",
			work.NodeID,
			err,
		)
	}

	return plan, nil
}

func (s *SearchWorkStore) completeAccess(
	ctx context.Context,
	work searchdomain.Work,
	checkpoint searchdomain.AccessCheckpoint,
) error {
	var err error
	next := work
	if count := len(checkpoint.Accepted); count > 0 {
		next.Cursor = issuedCursor(checkpoint.Accepted[count-1])
	}

	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			state, err := accessRecordFor(ctx, transaction, work.OrgID, work.NodeID)
			if err != nil {
				return err
			}

			if !sameAccess(state.Access, checkpoint.Access) {
				return searchdomain.ErrWorkChanged
			}

			if !checkpoint.PagesDone {
				return writeAccessProgress(ctx, transaction, next, record)
			}

			state.PagesPending = false
			if err := writeSearchRecord(
				ctx,
				transaction,
				searchAccessKey(work.OrgID, work.NodeID),
				state,
			); err != nil {
				return err
			}

			if !state.DependentsPending {
				clearSearchWork(transaction, work, record)

				return nil
			}

			next.Phase, next.Cursor = searchdomain.PhaseDependents, ""

			return writeAccessProgress(ctx, transaction, next, record)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.access.checkpoint_failed",
			"checkpoint access updates",
			work.NodeID,
			err,
		)
	}

	return nil
}
