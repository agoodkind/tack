package tidbcutover

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
)

var errRestoreMarkers = errors.New("unexpected restore_drill.pitr_markers contents")

// readRestoreMarkers returns all marker keys from restore_drill.pitr_markers
// ordered ascending.
func readRestoreMarkers(ctx context.Context, pool *sql.DB) ([]string, error) {
	rows, err := pool.QueryContext(
		ctx,
		"SELECT marker_key FROM restore_drill.pitr_markers ORDER BY marker_key",
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.restore_markers_query_failed",
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("query restore_drill.pitr_markers: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var markers []string

	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.cutover.restore_markers_scan_failed",
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("scan restore_drill.pitr_markers: %w", err)
		}

		markers = append(markers, key)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.restore_markers_iter_failed",
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("iterate restore_drill.pitr_markers: %w", err)
	}

	return markers, nil
}

// verifyRestoreMarkers checks restore_drill.pitr_markers on the restored
// cluster and confirms only before_cutoff survived the restore.
func verifyRestoreMarkers(ctx context.Context, restoreAdminPool *sql.DB) ([]string, error) {
	markers, err := readRestoreMarkers(ctx, restoreAdminPool)
	if err != nil {
		return nil, err
	}

	want := []string{beforeCutoffMarker}
	if !slices.Equal(markers, want) {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.restore_markers_mismatch",
			slog.Any("markers", markers),
			slog.String("err", errRestoreMarkers.Error()),
		)

		return markers, fmt.Errorf("%w: got %v, want %v", errRestoreMarkers, markers, want)
	}

	slog.InfoContext(
		ctx,
		"tidb.cutover.restore_markers_verified",
		slog.Int("marker_count", len(markers)),
	)

	return markers, nil
}

// dropRestoreDrill removes the temporary restore_drill database from the
// primary TiDB cluster after restore verification completes.
func dropRestoreDrill(ctx context.Context, primaryAdminPool *sql.DB) error {
	if _, err := primaryAdminPool.ExecContext(
		ctx,
		"DROP DATABASE IF EXISTS restore_drill",
	); err != nil {
		slog.ErrorContext(
			ctx,
			"tidb.cutover.restore_drill_drop_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("drop restore_drill database: %w", err)
	}

	slog.InfoContext(ctx, "tidb.cutover.restore_drill_dropped")

	return nil
}
