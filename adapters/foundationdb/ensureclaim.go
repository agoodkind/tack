package foundationdb

import (
	"context"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

func claimMismatch(err error) error {
	if err != nil {
		return err
	}

	return searchdomain.ErrWorkChanged
}

func desiredGenerationKey(class searchdomain.WorkClass, orgID, nodeID uuid.UUID) []byte {
	switch class {
	case searchdomain.WorkClassRescan:
		return searchScanKey(orgID)
	case searchdomain.WorkClassRollout:
		return searchRolloutGenerationKey(orgID)
	case searchdomain.WorkClassRebuild:
		return searchRebuildGenerationKey()
	case searchdomain.WorkClassLive,
		searchdomain.WorkClassAccess,
		searchdomain.WorkClassCleanup,
		searchdomain.WorkClassCopy:
	}

	return searchGenerationKey(orgID, nodeID)
}

// readProgress returns the stored checkpoint of record. It returns the
// first-page checkpoint when live work has a checkpoint from another
// revision or other work has a checkpoint from another generation. A rescan
// reads its scan state, which survives newer rescan requests.
func (s *SearchWorkStore) readProgress(
	ctx context.Context,
	transaction fdb.Transaction,
	class searchdomain.WorkClass,
	record searchWorkRecord,
) (searchProgressRecord, error) {
	initial := searchProgressRecord{
		Revision:   record.Revision,
		Generation: record.Generation,
		Projection: "",
		Cursor:     "",
		Ordinal:    0,
		Phase:      string(searchdomain.PhasePages),
	}
	if class == searchdomain.WorkClassRescan {
		return rescanProgress(ctx, transaction, record, initial)
	}

	var progress searchProgressRecord
	found, err := readSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(class), record.OrgID, record.NodeID),
		&progress,
	)
	if err != nil || !found {
		return initial, err
	}

	if class == searchdomain.WorkClassLive && progress.Revision != record.Revision {
		return initial, nil
	}

	if class != searchdomain.WorkClassLive && progress.Generation != record.Generation {
		return initial, nil
	}

	return progress, nil
}

// verifyClaim requires the pending record, desired generation, lease, and
// serving index to match work. It returns the pending record.
func (s *SearchWorkStore) verifyClaim(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
) (searchWorkRecord, error) {
	bucket := searchBucket(work.OrgID, work.NodeID)
	var record searchWorkRecord
	found, err := readSearchRecord(
		ctx,
		transaction,
		searchWorkKey(string(work.Class), bucket, work.OrgID, work.NodeID),
		&record,
	)
	if err != nil || !found || record.Generation != work.Generation {
		return record, claimMismatch(err)
	}

	desired, err := readSearchCounter(
		ctx,
		transaction,
		desiredGenerationKey(work.Class, work.OrgID, work.NodeID),
	)
	if err != nil || desired != work.Generation {
		return record, claimMismatch(err)
	}

	var claim searchClaimRecord
	found, err = readSearchRecord(
		ctx,
		transaction,
		searchClaimKey(string(work.Class), bucket, work.OrgID, work.NodeID),
		&claim,
	)
	if err != nil || !found {
		return record, claimMismatch(err)
	}

	if claim.Owner != work.Owner || claim.Generation != work.Generation ||
		claim.Target != work.Target ||
		claim.Mirror != work.Mirror ||
		!claim.LeaseUntil.After(s.clock.Now()) {
		return record, searchdomain.ErrWorkChanged
	}

	scope, err := readClaimScope(ctx, transaction)
	if err != nil {
		return record, err
	}

	target, mirror, claimable := scope.targets(work.Class)
	if !claimable || target != work.Target || mirror != work.Mirror {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.work.target_changed",
			slog.String("index", work.Target),
			slog.String("mirror", work.Mirror),
			slog.String("node_id", work.NodeID.String()),
		)

		return record, searchdomain.ErrWorkChanged
	}

	return record, nil
}
