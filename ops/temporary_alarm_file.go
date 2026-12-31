package ops

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"syscall"
)

// backupAlarmPartialSuffix sets temporary names for security tests.
var backupAlarmPartialSuffix = randomBackupAlarmPartialSuffix

// randomBackupAlarmPartialSuffix generates an unpredictable 64-bit suffix.
func randomBackupAlarmPartialSuffix(ctx context.Context) (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		wrapped := fmt.Errorf("draw temporary name: %w", err)
		slog.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_partial_refused",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	return hex.EncodeToString(raw[:]), nil
}

// stageBackupAlarmState creates a unique adjacent temporary with exclusive,
// no-follow opening. The caller may rename only this returned path. Random
// suffixes isolate overlapping saves and prevent one writer from deleting or
// renaming another writer's bytes.
//
// Other temporary files may belong to active writers or interrupted runs.
// Timestamps cannot distinguish them safely, including the interval before a
// live writer's rename. This function leaves those small files for operators.
func stageBackupAlarmState(ctx context.Context, path string, body []byte) (string, error) {
	suffix, err := backupAlarmPartialSuffix(ctx)
	if err != nil {
		return "", err
	}

	partial := path + ".partial." + suffix
	file, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		wrapped := fmt.Errorf("create %s: %w", partial, err)
		slog.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_partial_refused",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	if _, err := file.Write(body); err != nil {
		_ = file.Close()
		_ = os.Remove(partial)
		wrapped := fmt.Errorf("write %s: %w", partial, err)
		slog.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_partial_refused",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	if err := file.Close(); err != nil {
		_ = os.Remove(partial)
		wrapped := fmt.Errorf("close %s: %w", partial, err)
		slog.ErrorContext(
			ctx,
			"backup.staleness.alarm_state_partial_refused",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	return partial, nil
}
