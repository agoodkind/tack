package foundationdb

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// projectionGate reports whether a claim must leave record pending.
// Live and copy work remain pending when this writer does not produce the
// organization's active projection. If this writer is newer, it requests
// activation unless a pending rescan already targets this projection or a
// newer one. A rescan that recomputes another writer's projection remains
// pending for that writer.
func projectionGate(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	class searchdomain.WorkClass,
	record searchWorkRecord,
) (bool, error) {
	switch class {
	case searchdomain.WorkClassLive, searchdomain.WorkClassCopy:
		state, _, err := readProjectionState(ctx, transaction, record.OrgID)
		if err != nil || state.writerProjection() {
			return false, err
		}

		if state.olderThanWriter() {
			return true, requestProjectionActivation(ctx, transaction, now, record.OrgID)
		}

		return true, nil
	case searchdomain.WorkClassRescan:
		scan, found, err := readScanState(ctx, transaction, record.OrgID)
		if err != nil || !found || scan.Projection == nil {
			return false, err
		}

		return !writerTarget(*scan.Projection), nil
	case searchdomain.WorkClassAccess,
		searchdomain.WorkClassCleanup,
		searchdomain.WorkClassRollout,
		searchdomain.WorkClassRebuild:
	}

	return false, nil
}

// requestProjectionActivation requests a rescan that activates this
// writer's projection unless a pending rescan already targets this writer's
// projection or a newer one.
func requestProjectionActivation(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	orgID uuid.UUID,
) error {
	scan, found, err := readScanState(ctx, transaction, orgID)
	if err != nil {
		return err
	}

	if found && scan.Projection != nil &&
		!versionBefore(scan.Projection.Renderer, scan.Projection.Format) {
		return nil
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.projection.activation_requested",
		slog.String("org_id", orgID.String()),
		slog.Int("renderer", node.SearchRendererVersion),
		slog.Int("format", searchProjectionFormat),
	)

	return requestSearchRescan(
		ctx,
		transaction,
		now,
		orgID,
		searchRescanRequest{
			AllContent: false,
			Names:      nil,
			TypeKeys:   nil,
			Features:   nil,
			Access:     false,
			Projection: true,
		},
	)
}

func writerTarget(target searchProjectionTarget) bool {
	return target.Renderer == node.SearchRendererVersion && target.Format == searchProjectionFormat
}

// restartObsoleteProjection schedules a new content revision for work's
// node when projection differs from the organization's active identity.
// It clears work's claim and reports whether it scheduled the revision.
func restartObsoleteProjection(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	work searchdomain.Work,
	projection string,
) (bool, error) {
	err := requireActiveProjection(ctx, transaction, work.OrgID, projection)
	if !errors.Is(err, node.ErrContentChanged) {
		return false, err
	}

	transaction.Clear(
		fdb.Key(
			searchClaimKey(
				string(work.Class),
				searchBucket(work.OrgID, work.NodeID),
				work.OrgID,
				work.NodeID,
			),
		),
	)
	if _, err := scheduleSearchChange(
		ctx,
		transaction,
		now,
		work.OrgID,
		work.NodeID,
		searchChangeContent,
	); err != nil {
		return true, err
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.work.projection_changed",
		slog.String("node_id", work.NodeID.String()),
		slog.String("class", string(work.Class)),
		slog.Int64("generation", work.Generation),
	)

	return true, nil
}
