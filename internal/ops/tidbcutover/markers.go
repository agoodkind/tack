package tidbcutover

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/internal/clock"
)

const (
	beforeCutoffMarker = "before_cutoff"
	afterCutoffMarker  = "after_cutoff"
	restoreMarkerPause = 12 * time.Second
)

// seedRestoreMarkers creates restore_drill.pitr_markers, inserts before and
// after cutoff markers separated by pause, and returns the RFC3339 cutoff.
func seedRestoreMarkers(
	ctx context.Context,
	adminPool *sql.DB,
	pause time.Duration,
) (string, error) {
	setupStatements := []string{
		"CREATE DATABASE IF NOT EXISTS restore_drill CHARACTER SET utf8mb4 COLLATE utf8mb4_bin",
		`CREATE TABLE IF NOT EXISTS restore_drill.pitr_markers (
			marker_key VARCHAR(32) PRIMARY KEY,
			recorded_at TIMESTAMP(6) NOT NULL
		)`,
		"DELETE FROM restore_drill.pitr_markers",
	}
	for _, statement := range setupStatements {
		if _, err := adminPool.ExecContext(ctx, statement); err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.cutover.restore_markers_setup_failed",
				slog.String("err", err.Error()),
			)

			return "", fmt.Errorf("prepare restore_drill.pitr_markers: %w", err)
		}
	}

	if err := insertRestoreMarker(ctx, adminPool, beforeCutoffMarker); err != nil {
		return "", err
	}

	if err := waitRestorePause(ctx, pause); err != nil {
		return "", err
	}

	restoredAt := clock.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	if err := waitRestorePause(ctx, pause); err != nil {
		return "", err
	}

	if err := insertRestoreMarker(ctx, adminPool, afterCutoffMarker); err != nil {
		return "", err
	}

	slog.InfoContext(
		ctx,
		"tidb.cutover.restore_markers_seeded",
		slog.String("restored_at", restoredAt),
	)

	return restoredAt, nil
}

func insertRestoreMarker(ctx context.Context, adminPool *sql.DB, key string) error {
	const insertSQL = "INSERT INTO restore_drill.pitr_markers (marker_key, recorded_at) VALUES (?, ?)"
	if _, err := adminPool.ExecContext(ctx, insertSQL, key, clock.Now().UTC()); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.restore_marker_insert_failed",
			slog.String("marker", key),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("insert %s marker: %w", key, err)
	}

	return nil
}

func waitRestorePause(ctx context.Context, pause time.Duration) error {
	if pause <= 0 {
		if err := ctx.Err(); err != nil {
			slog.ErrorContext(ctx, "tidb.cutover.pause_canceled", slog.String("err", err.Error()))

			return fmt.Errorf("wait for TiDB PITR marker separation: %w", err)
		}

		return nil
	}

	timer := time.NewTimer(pause)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		err := ctx.Err()
		slog.ErrorContext(ctx, "tidb.cutover.pause_canceled", slog.String("err", err.Error()))

		return fmt.Errorf("wait for TiDB PITR marker separation: %w", err)
	case <-timer.C:
		return nil
	}
}
