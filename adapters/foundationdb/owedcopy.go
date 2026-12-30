package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// Commit owed replacement work in the serving checkpoint transaction.
// Preserve an existing copy that starts at the missed page or an earlier
// page. Save every unexpired document/index deadline even when that copy
// already exists. A new copy starts with the cursor before the missed page.
func scheduleMirrorCopy(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	intent searchdomain.WriteIntent,
	revision int64,
) error {
	work, missed := intent.Work, *intent.MirrorMissed
	if now.Before(missed.Deadline) {
		copyWork := work
		copyWork.Class = searchdomain.WorkClassCopy
		if err := recordPendingWrite(ctx, transaction, copyWork, missed); err != nil {
			return err
		}
	}

	existing, found, err := readSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassCopy,
		work.OrgID,
		work.NodeID,
	)
	if err != nil {
		return err
	}

	var previous *searchWorkRecord
	if found {
		covered, coverErr := copyCovers(
			ctx,
			transaction,
			existing,
			work.Generation,
			revision,
			missed.Ordinal,
		)
		if coverErr != nil || covered {
			return coverErr
		}

		previous = &existing
	}

	if err := writeSearchWork(
		ctx,
		transaction,
		searchdomain.WorkClassCopy,
		searchWorkRecord{
			OrgID:      work.OrgID,
			NodeID:     work.NodeID,
			Generation: work.Generation,
			Revision:   revision,
			Deleted:    false,
			EnqueuedAt: now,
		},
		previous,
	); err != nil {
		return err
	}

	return writeSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(searchdomain.WorkClassCopy), work.OrgID, work.NodeID),
		searchProgressRecord{
			Revision:   revision,
			Generation: work.Generation,
			Projection: work.Projection,
			Cursor:     work.Cursor,
			Ordinal:    missed.Ordinal,
			Phase:      string(searchdomain.PhasePages),
		},
	)
}

// copyCovers returns false when the copy record has a different generation
// or revision from the requested values. For a matching copy record, it
// returns true with any checkpoint read error. It returns true when the
// checkpoint is missing or has a different generation or revision from the
// copy record. Otherwise, it returns whether the checkpoint ordinal is at or
// before the missed ordinal. readProgress restarts copy work at ordinal zero
// when the checkpoint is missing or has a different generation from the copy
// record.
func copyCovers(
	ctx context.Context,
	transaction fdb.Transaction,
	existing searchWorkRecord,
	generation int64,
	revision int64,
	ordinal uint64,
) (bool, error) {
	if existing.Generation != generation || existing.Revision != revision {
		return false, nil
	}

	var progress searchProgressRecord
	started, err := readSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(searchdomain.WorkClassCopy), existing.OrgID, existing.NodeID),
		&progress,
	)
	if err != nil || !started {
		return true, err
	}

	stale := progress.Generation != existing.Generation || progress.Revision != existing.Revision

	return stale || progress.Ordinal <= ordinal, nil
}
