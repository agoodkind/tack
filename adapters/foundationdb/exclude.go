package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// searchFailureLimit is the number of counted failures at or above which ops
// search verify lists a work item as stuck. Release logs the item once when
// its count equals the limit. The item stays pending and keeps retrying in
// every class. The worker counts a failed FoundationDB read, access
// compilation, or page encoding. The worker never counts a failed OpenSearch
// operation. Work stays pending throughout an engine outage, an HTTP 429
// from the ML Commons memory circuit breaker, or a model redeploy that
// causes it to fail.
const searchFailureLimit = 5

// failureOutcome reports the result of recording one failure. LimitCrossed
// reports whether the counted failure set the work item's attempt count to
// searchFailureLimit. Attempts is the count after the failure. ItemID
// identifies the item.
type failureOutcome struct {
	LimitCrossed bool
	Attempts     int64
	ItemID       string
}

// searchExclusionRecord is the exclusion of one node. Class and Index are
// the work class and physical index of the failure that excluded the node.
type searchExclusionRecord struct {
	Class      string    `json:"class"`
	Index      string    `json:"index"`
	Reason     string    `json:"reason"`
	ExcludedAt time.Time `json:"excluded_at"`
}

// Exclude excludes the node of the claimed work from search and records
// reason in its exclusion.
//
// The transaction clears the recorded access keys.
//
//   - An excluded node loses its search access keys.
func (s *SearchWorkStore) Exclude(
	ctx context.Context,
	work searchdomain.Work,
	reason string,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.exclude")(&operationErr)
	operationErr = s.exclude(ctx, work, reason)

	return operationErr
}

// countFailure increments the work item's attempt count. It marks the
// failure that sets the count to searchFailureLimit and identifies the item.
func countFailure(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
) (failureOutcome, error) {
	outcome := failureOutcome{LimitCrossed: false, Attempts: 0, ItemID: ""}
	attempts, err := incrementSearchCounter(
		ctx,
		transaction,
		searchAttemptKey(string(work.Class), work.OrgID, work.NodeID),
	)
	if err != nil {
		return outcome, err
	}

	outcome.Attempts = attempts
	if attempts != searchFailureLimit {
		return outcome, nil
	}

	outcome.LimitCrossed = true
	outcome.ItemID, err = searchItemID(ctx, transaction, work.Class, work.OrgID, work.NodeID)

	return outcome, err
}

func (s *SearchWorkStore) exclude(
	ctx context.Context,
	work searchdomain.Work,
	reason string,
) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			return s.excludeNode(ctx, transaction, work, record, reason)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.exclude_failed",
			"exclude node from search",
			work.NodeID,
			err,
		)
	}

	logSearchExclusion(ctx, work, reason)

	return nil
}

// recordFailure increments the work item's attempt count for a counted
// failure. It stores the failure message, keeps the work pending, and delays
// the next claim by the longer of searchRetryDelay and failure.RetryAfter.
// When failure.Pending is non-nil, it stores that value as the pending write
// record for the class and node. The outcome reports whether the failure
// sets the count to the limit.
func (s *SearchWorkStore) recordFailure(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	failure searchdomain.Failure,
) (failureOutcome, error) {
	outcome := failureOutcome{LimitCrossed: false, Attempts: 0, ItemID: ""}
	if failure.Counted {
		var err error
		outcome, err = countFailure(ctx, transaction, work)
		if err != nil {
			return outcome, err
		}
	}

	if failure.Pending != nil {
		if err := recordPendingWrite(ctx, transaction, work, *failure.Pending); err != nil {
			return outcome, err
		}
	}

	transaction.Set(
		fdb.Key(searchErrorKey(string(work.Class), work.OrgID, work.NodeID)),
		[]byte(failure.Message),
	)

	return outcome, writeSearchRecord(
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
			LeaseUntil: s.clock.Now().Add(max(searchRetryDelay, failure.RetryAfter)),
			Target:     work.Target,
			Mirror:     work.Mirror,
		},
	)
}
