package foundationdb

import (
	"context"
	"strconv"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// RecordMirrorMiss preserves an unexpired mirror deadline without requiring
// the original claim.
//
// A changed revision, absent live work, or different replacement ends the
// copy obligation. During paused Switching, save the deadline as live
// pending state without adding copy work after the final drain. Later live
// claims observe that deadline whether the replacement remains a mirror or
// becomes the serving index. Outside that pause, the pending copy retains
// the deadline.
//
//   - An unexpired deadline can survive a missed mirror write.
func (s *SearchWorkStore) RecordMirrorMiss(
	ctx context.Context,
	intent searchdomain.WriteIntent,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.record_mirror_miss")(&operationErr)
	operationErr = s.recordMirrorMiss(ctx, intent)

	return operationErr
}

// An expired claim can still owe a mirror write at the current node
// revision. Use the current generation when preserving that obligation after
// claim loss.
func owedMirrorCopy(
	ctx context.Context,
	transaction fdb.Transaction,
	intent searchdomain.WriteIntent,
	revision int64,
) (searchdomain.WriteIntent, claimScope, bool, error) {
	work := intent.Work
	var scope claimScope
	current, err := readSearchCounter(ctx, transaction, searchRevisionKey(work.OrgID, work.NodeID))
	if err != nil || current != revision {
		return intent, scope, false, err
	}

	if _, livePending, err := readSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassLive,
		work.OrgID,
		work.NodeID,
	); err != nil ||
		!livePending {
		return intent, scope, false, err
	}

	scope, err = readClaimScope(ctx, transaction)
	if err != nil {
		return intent, scope, false, err
	}

	if _, mirror, _ := scope.targets(
		searchdomain.WorkClassLive,
	); mirror != intent.MirrorMissed.Index {
		return intent, scope, false, nil
	}

	generation, err := readSearchCounter(
		ctx,
		transaction,
		searchGenerationKey(work.OrgID, work.NodeID),
	)
	if err != nil {
		return intent, scope, false, err
	}

	intent.Work.Generation = generation

	return intent, scope, true, nil
}

func (s *SearchWorkStore) recordMirrorMiss(
	ctx context.Context,
	intent searchdomain.WriteIntent,
) error {
	var err error
	now := s.clock.Now()
	if intent.MirrorMissed == nil || !now.Before(intent.MirrorMissed.Deadline) {
		return nil
	}

	revision, err := strconv.ParseInt(intent.Page.Revision, 10, 64)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.revision_invalid",
			"parse missed page revision",
			intent.Work.NodeID,
			err,
		)
	}

	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			current, scope, owed, err := owedMirrorCopy(ctx, transaction, intent, revision)
			if err != nil || !owed {
				return err
			}

			if scope.rebuild.State == searchdomain.RebuildSwitching && scope.rebuild.Paused {
				return recordPendingWrite(ctx, transaction, current.Work, *current.MirrorMissed)
			}

			return scheduleMirrorCopy(ctx, transaction, now.UTC(), current, revision)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.mirror_miss_failed",
			"record missed mirror write",
			intent.Work.NodeID,
			err,
		)
	}

	return nil
}
