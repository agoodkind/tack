package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// finishDeletedClass clears the finished work class of a deleted node. The
// cleanup and access classes of a deleted node finish independently. The
// class that finishes last clears every remaining search key of the node.
func finishDeletedClass(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	record searchWorkRecord,
) error {
	clearSearchWork(transaction, work, record)
	other := searchdomain.WorkClassAccess
	if work.Class == searchdomain.WorkClassAccess {
		other = searchdomain.WorkClassCleanup
	}

	_, pending, err := readSearchWork(ctx, transaction, other, work.OrgID, work.NodeID)
	if err != nil || pending {
		return err
	}

	return clearDeletedSearchState(ctx, transaction, work)
}

// clearDeletedSearchState removes every search key of a deleted node after
// its documents are retired and its counterparts are scheduled.
func clearDeletedSearchState(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
) error {
	transaction.Clear(fdb.Key(searchGenerationKey(work.OrgID, work.NodeID)))
	transaction.Clear(fdb.Key(searchRevisionKey(work.OrgID, work.NodeID)))
	transaction.Clear(fdb.Key(searchAccessKey(work.OrgID, work.NodeID)))
	if err := clearPropertyWarnings(ctx, transaction, work.OrgID, work.NodeID); err != nil {
		return err
	}

	fanout, err := fdb.PrefixRange(searchFanoutPrefix(work.OrgID, work.NodeID))
	if err != nil {
		return searchReadFailure(ctx, "create deleted fanout range", err)
	}

	transaction.ClearRange(fanout)
	bucket := searchBucket(work.OrgID, work.NodeID)

	for _, class := range searchNodeClasses {
		existing, found, err := readSearchWork(ctx, transaction, class, work.OrgID, work.NodeID)
		if err != nil {
			return err
		}

		if found {
			removeSearchWork(transaction, class, existing)
		}

		transaction.Clear(fdb.Key(searchClaimKey(string(class), bucket, work.OrgID, work.NodeID)))
		transaction.Clear(fdb.Key(searchCursorKey(string(class), work.OrgID, work.NodeID)))
		transaction.Clear(fdb.Key(searchErrorKey(string(class), work.OrgID, work.NodeID)))
		transaction.Clear(fdb.Key(searchAttemptKey(string(class), work.OrgID, work.NodeID)))
		clearPendingWrites(transaction, class, work.OrgID, work.NodeID)
	}

	return nil
}
