package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// Claim leases one item of the requested class. A rescan claim first runs
// one bounded step of the projection sweep. One read finds pending buckets
// and each bucket's first age key. The store rotation selects the first
// bucket among the ClaimBucketChoices buckets with the oldest first items.
// Claim tries the rest of those buckets in rotation order, then the
// remaining buckets oldest first. Within each bucket, it claims the oldest
// claimable item.
//
// Claim returns false and a nil error when the pending buckets do not
// contain a claimable item. The store.search_work.claim operation records
// an empty claim as a success.
//
//   - One worker can lease a pending item.
func (s *SearchWorkStore) Claim(
	ctx context.Context,
	class searchdomain.WorkClass,
	owner string,
	lease time.Duration,
) (searchdomain.Work, bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.claim")(&operationErr)
	work, claimed, operationErr := s.claim(ctx, class, owner, lease)

	return work, claimed, operationErr
}

func (s *SearchWorkStore) claim(
	ctx context.Context,
	class searchdomain.WorkClass,
	owner string,
	lease time.Duration,
) (searchdomain.Work, bool, error) {
	var work searchdomain.Work
	var claimed bool
	var err error
	var none searchdomain.Work
	if owner == "" || lease <= 0 {
		return none, false, searchStorageError(
			ctx,
			"search.work.claim_invalid",
			"validate claim owner and lease",
			uuid.Nil,
			errOwnerAndPositiveLeaseAreRequired,
		)
	}

	if class == searchdomain.WorkClassRescan {
		if err := s.sweepProjections(ctx); err != nil {
			return none, false, searchStorageError(
				ctx,
				"search.projection.sweep_failed",
				"sweep organization projections",
				uuid.Nil,
				err,
			)
		}
	}

	pending, err := s.pendingBuckets(ctx, class)
	if err != nil || len(pending) == 0 {
		return none, false, err
	}

	for _, bucket := range claimOrder(pending, s.rotation.Add(1)) {
		work, claimed, err = s.claimBucket(ctx, class, bucket, owner, lease)
		if err != nil {
			return none, false, err
		}

		if claimed {
			return work, true, nil
		}
	}

	return none, false, nil
}

// claimFirstItem claims the first current work item among the age keys in
// items. It clears each age key of a stale record it reads before that item.
func (s *SearchWorkStore) claimFirstItem(
	ctx context.Context,
	transaction fdb.Transaction,
	class searchdomain.WorkClass,
	bucket int,
	owner string,
	lease time.Duration,
	scope claimScope,
	items []fdb.KeyValue,
) (searchdomain.Work, bool, error) {
	var none searchdomain.Work

	for _, item := range items {
		record, current, err := readAgedWork(ctx, transaction, class, bucket, item.Key)
		if err != nil {
			return none, false, err
		}

		if !current {
			transaction.Clear(item.Key)

			continue
		}

		candidate, claimed, err := s.claimWorkItem(
			ctx,
			transaction,
			class,
			owner,
			lease,
			scope,
			record,
		)
		if err != nil || claimed {
			return candidate, claimed, err
		}
	}

	return none, false, nil
}
