package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

// backupLastReadingPath returns the configured local cache path.
func backupLastReadingPath(cfg *config.Config) string {
	return filepath.Join(cfg.BackupRoot, backupLastReadingFile)
}

// loadBackupLastReadings treats absent files as initial empty state. Read or
// decode failures log the cause and return empty state, leaving unreadable
// metrics stale rather than trusting a damaged historical record.
func loadBackupLastReadings(ctx context.Context, cfg *config.Config) backupLastReadings {
	empty := backupLastReadings{Readings: map[string]backupLastReading{}}
	path := backupLastReadingPath(cfg)
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty
	}

	if err != nil {
		telemetry.L(ctx).WarnContext(
			ctx,
			"backup.staleness.last_reading_unreadable",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return empty
	}

	var record backupLastReadings
	if err := json.Unmarshal(body, &record); err != nil {
		telemetry.L(ctx).WarnContext(
			ctx,
			"backup.staleness.last_reading_unreadable",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return empty
	}

	if record.Readings == nil {
		record.Readings = map[string]backupLastReading{}
	}

	return record
}

// saveBackupLastReadings atomically replaces cached state through a rename.
// Failures log the cause without stopping the check. An older or absent cache
// can only trigger an earlier alarm during the next outage.
func saveBackupLastReadings(ctx context.Context, cfg *config.Config, record backupLastReadings) {
	logger := telemetry.L(ctx)
	path := backupLastReadingPath(cfg)
	body, err := json.Marshal(record)
	if err != nil {
		logger.ErrorContext(
			ctx,
			"backup.staleness.last_reading_write_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return
	}

	if err := os.MkdirAll(cfg.BackupRoot, backupRootMode); err != nil {
		logger.ErrorContext(
			ctx,
			"backup.staleness.last_reading_write_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return
	}

	partial, err := stageBackupAlarmState(ctx, path, body)
	if err != nil {
		logger.ErrorContext(
			ctx,
			"backup.staleness.last_reading_write_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return
	}

	if err := os.Rename(partial, path); err != nil {
		// Only this invocation's temporary file requires cleanup.
		_ = os.Remove(partial)
		renameErr := fmt.Errorf("rename %s into place: %w", partial, err)
		logger.ErrorContext(
			ctx,
			"backup.staleness.last_reading_write_failed",
			slog.String("path", path),
			slog.String("err", renameErr.Error()),
		)

		return
	}

	logger.DebugContext(
		ctx,
		"backup.staleness.last_reading_written",
		slog.String("path", path),
		slog.Int("reading_count", len(record.Readings)),
	)
}
