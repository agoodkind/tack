// Each guest records accepted fault email in a local file under its mounted
// backup root and reads shared state separately. Missing or unreadable local
// state permits an initial email unless shared evidence or primary deferral
// prevents the guest from sending it.

package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

const backupRootMode = 0o750

// backupAlarmStateFile identifies the local fault acceptance record.
const backupAlarmStateFile = "staleness-alarm-state.json"

// backupAlarmState records metric acceptance times in UTC. Generation counts
// shared writes and identifies the shared generation last cached locally.
type backupAlarmState struct {
	Alarmed    map[string]time.Time `json:"alarmed"`
	Generation int                  `json:"generation"`
}

// backupAlarmStatePath returns the configured local state path.
func backupAlarmStatePath(cfg *config.Config) string {
	return filepath.Join(cfg.BackupRoot, backupAlarmStateFile)
}

// loadBackupAlarmState returns empty initial state for an absent file. Read or
// decode failures log their cause and permit alarm delivery instead of trusting
// damaged acceptance records.
func loadBackupAlarmState(ctx context.Context, cfg *config.Config) backupAlarmState {
	empty := backupAlarmState{Alarmed: map[string]time.Time{}, Generation: 0}
	path := backupAlarmStatePath(cfg)
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty
	}

	if err != nil {
		telemetry.L(ctx).WarnContext(
			ctx,
			"backup.staleness.alarm_state_unreadable",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return empty
	}

	var state backupAlarmState
	if err := json.Unmarshal(body, &state); err != nil {
		telemetry.L(ctx).WarnContext(
			ctx,
			"backup.staleness.alarm_state_unreadable",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return empty
	}

	if state.Alarmed == nil {
		state.Alarmed = map[string]time.Time{}
	}

	return state
}

// saveBackupAlarmState atomically replaces the prior record by rename to avoid
// partial state after interruption. Failed writes log the cause and permit
// repeated delivery rather than suppressing an unrecorded alarm.
func saveBackupAlarmState(ctx context.Context, cfg *config.Config, state backupAlarmState) {
	logger := telemetry.L(ctx)
	path := backupAlarmStatePath(cfg)
	body, err := json.Marshal(state)
	if err != nil {
		logger.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_write_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return
	}

	if err := os.MkdirAll(cfg.BackupRoot, backupRootMode); err != nil {
		logger.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_write_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return
	}

	partial, err := stageBackupAlarmState(ctx, path, body)
	if err != nil {
		logger.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_write_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return
	}

	if err := os.Rename(partial, path); err != nil {
		// This invocation owns the temporary file that requires removal.
		_ = os.Remove(partial)
		renameErr := fmt.Errorf("rename %s into place: %w", partial, err)
		logger.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_write_failed",
			slog.String("path", path),
			slog.String("err", renameErr.Error()),
		)

		return
	}

	logger.InfoContext(
		ctx,
		"backup.staleness.alarm_state_written",
		slog.String("path", path),
		slog.Int("generation", state.Generation),
		slog.Int("alarmed_count", len(state.Alarmed)),
	)
}
