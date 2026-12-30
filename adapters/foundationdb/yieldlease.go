package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// Release records one failure and delays the next claim of the same work.
//
// The work stays pending in every class. Release logs the work item once
// when a counted failure sets its attempt count to searchFailureLimit. The
// item keeps retrying.
//
//   - A failure can delay the next claim.
func (s *SearchWorkStore) Release(
	ctx context.Context,
	work searchdomain.Work,
	failure searchdomain.Failure,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.release")(&operationErr)
	operationErr = s.release(ctx, work, failure)

	return operationErr
}

// clearSearchWork removes the finished record, its class-age entry, claim,
// checkpoint, error, and attempt count of work's class. record is the
// pending record the claim verification read.
func clearSearchWork(transaction fdb.Transaction, work searchdomain.Work, record searchWorkRecord) {
	class := string(work.Class)
	bucket := searchBucket(work.OrgID, work.NodeID)
	removeSearchWork(transaction, work.Class, record)
	transaction.Clear(fdb.Key(searchClaimKey(class, bucket, work.OrgID, work.NodeID)))
	transaction.Clear(fdb.Key(searchCursorKey(class, work.OrgID, work.NodeID)))
	transaction.Clear(fdb.Key(searchErrorKey(class, work.OrgID, work.NodeID)))
	transaction.Clear(fdb.Key(searchAttemptKey(class, work.OrgID, work.NodeID)))
	clearPendingWrites(transaction, work.Class, work.OrgID, work.NodeID)
}

func (s *SearchWorkStore) release(
	ctx context.Context,
	work searchdomain.Work,
	failure searchdomain.Failure,
) error {
	var err error
	var outcome failureOutcome
	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			_, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			outcome, err = s.recordFailure(ctx, transaction, work, failure)

			return err
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.release_failed",
			"release failed search work",
			work.NodeID,
			err,
		)
	}

	logFailureOutcome(ctx, work, outcome, failure.Message)

	return nil
}
