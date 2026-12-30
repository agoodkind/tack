package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// WaitRebuild releases the rebuild claim for the retry delay without
// recording a failure.
//
// The replacement waits for leases, copies, pending page work, or sessions.
//
//   - A delayed claim retains its previous failure count.
func (s *SearchRebuildStore) WaitRebuild(ctx context.Context, work searchdomain.Work) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.wait")(&operationErr)
	operationErr = s.waitRebuild(ctx, work)

	return operationErr
}

func (s *SearchRebuildStore) waitRebuild(ctx context.Context, work searchdomain.Work) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if _, verifyErr := s.work.verifyClaim(ctx, transaction, work); verifyErr != nil {
				return verifyErr
			}

			return writeSearchRecord(
				ctx,
				transaction,
				searchClaimKey(
					string(work.Class),
					searchBucket(work.OrgID, work.NodeID),
					work.OrgID,
					work.NodeID,
				),
				searchClaimRecord{
					Owner:      "",
					Generation: work.Generation,
					LeaseUntil: s.work.clock.Now().Add(searchRetryDelay),
					Target:     work.Target,
					Mirror:     work.Mirror,
				},
			)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rebuild.wait_failed",
			"delay index replacement",
			uuid.Nil,
			err,
		)
	}

	return nil
}

func (s *SearchRebuildStore) scheduleRebuild(
	ctx context.Context,
	transaction fdb.Transaction,
	rebuild searchdomain.Rebuild,
) error {
	if writeErr := writeSearchRecord(
		ctx,
		transaction,
		searchRebuildKey(),
		rebuildRecordFor(rebuild),
	); writeErr != nil {
		return writeErr
	}

	return writeSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassRebuild,
		searchWorkRecord{
			OrgID:      uuid.Nil,
			NodeID:     uuid.Nil,
			Generation: rebuild.Generation,
			Revision:   0,
			Deleted:    false,
			EnqueuedAt: s.work.clock.Now().UTC(),
		},
		nil,
	)
}
