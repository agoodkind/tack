package foundationdb

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

func searchRecordPlanFor(change searchChange, class searchdomain.WorkClass) searchRecordPlan {
	return searchRecordPlans[change][class]
}

func applySearchRecordPlan(
	ctx context.Context,
	transaction fdb.Transaction,
	class searchdomain.WorkClass,
	plan searchRecordPlan,
	current searchWorkRecord,
) error {
	bucket := searchBucket(current.OrgID, current.NodeID)
	cursorKey := fdb.Key(searchCursorKey(string(class), current.OrgID, current.NodeID))
	existing, found, err := readSearchWork(ctx, transaction, class, current.OrgID, current.NodeID)
	if err != nil {
		return err
	}

	if plan == searchRecordRemove {
		if found {
			removeSearchWork(transaction, class, existing)
		}

		transaction.Clear(
			fdb.Key(searchClaimKey(string(class), bucket, current.OrgID, current.NodeID)),
		)
		transaction.Clear(cursorKey)
		clearPendingWrites(transaction, class, current.OrgID, current.NodeID)

		return nil
	}

	if !found && plan != searchRecordPut {
		return nil
	}

	next := current
	var previous *searchWorkRecord
	if found {
		previous = &existing
	}

	if plan == searchRecordRewrite {
		next.Revision = existing.Revision
		next.Deleted = existing.Deleted
	} else {
		transaction.Clear(cursorKey)
	}

	return writeSearchWork(ctx, transaction, class, next, previous)
}

func earliestSearchTime(first, second time.Time) time.Time {
	if first.IsZero() || second.Before(first) {
		return second
	}

	return first
}

// searchBucket returns the first SHA-256 byte of the organization and node
// identity. Each organization and node pair has one bucket. Different nodes
// of one organization can have different buckets.
func searchBucket(orgID, nodeID uuid.UUID) int {
	var identity [32]byte
	copy(identity[:16], orgID[:])
	copy(identity[16:], nodeID[:])
	digest := sha256.Sum256(identity[:])

	return int(digest[0])
}
