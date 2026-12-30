package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// Wait releases the rollout claim for the retry delay without recording a
// failure.
//
// The rollout waits for pending page work or open sessions.
//
//   - A delayed claim retains its previous failure count.
func (s *SearchAccessRolloutStore) Wait(ctx context.Context, work searchdomain.Work) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.wait")(&operationErr)
	operationErr = s.wait(ctx, work)

	return operationErr
}

func (s *SearchAccessRolloutStore) wait(ctx context.Context, work searchdomain.Work) error {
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
			"search.rollout.wait_failed",
			"delay access rollout of authority "+work.OrgID.String(),
			uuid.Nil,
			err,
		)
	}

	return nil
}
