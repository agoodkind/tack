package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// scheduleCopy skips nodes with pending live work. Every live claim during
// copying writes the replacement index as its mirror. A live claim uses
// scheduleMirrorCopy to schedule its own copy when the replacement index
// misses a page that the serving index accepted. Verification schedules a
// copy for any page that live work wrote before mirroring began. A node that
// search never indexed receives its first revision here with the write
// versions of its authority.
func scheduleCopy(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) error {
	if _, livePending, err := readSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassLive,
		orgID,
		nodeID,
	); err != nil ||
		livePending {
		return err
	}

	generation, err := readSearchCounter(ctx, transaction, searchGenerationKey(orgID, nodeID))
	if err != nil {
		return err
	}

	revision, err := readSearchCounter(ctx, transaction, searchRevisionKey(orgID, nodeID))
	if err != nil {
		return err
	}

	if revision == 0 {
		if generation == 0 {
			if generation, err = incrementSearchCounter(
				ctx,
				transaction,
				searchGenerationKey(orgID, nodeID),
			); err != nil {
				return err
			}
		}

		revision = generation
		writeSearchCounter(transaction, searchRevisionKey(orgID, nodeID), revision)
		if err := initializeSearchAccess(ctx, transaction, orgID, nodeID); err != nil {
			return err
		}
	}

	existing, found, err := readSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassCopy,
		orgID,
		nodeID,
	)
	if err != nil {
		return err
	}

	var previous *searchWorkRecord
	if found {
		previous = &existing
	}

	transaction.Clear(fdb.Key(searchCursorKey(string(searchdomain.WorkClassCopy), orgID, nodeID)))

	return writeSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassCopy,
		searchWorkRecord{
			OrgID:      orgID,
			NodeID:     nodeID,
			Generation: generation,
			Revision:   revision,
			Deleted:    false,
			EnqueuedAt: now,
		},
		previous,
	)
}

// CopiesPending reports whether any copy item remains.
//
// The worker checks for outstanding work before completing the copy.
//
//   - One outstanding item returns true.
func (s *SearchRebuildStore) CopiesPending(ctx context.Context) (bool, error) {
	pending, err := s.work.pendingBuckets(ctx, searchdomain.WorkClassCopy)
	if err != nil {
		return false, err
	}

	return len(pending) > 0, nil
}
