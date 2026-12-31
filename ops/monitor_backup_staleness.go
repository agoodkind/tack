// Staleness checks date backup successes, print readings, and return failure
// when any mechanism exceeds its threshold. Alarm transitions report newly
// stale mechanisms once and record recovery for later fault detection.

package ops

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

// RunBackupStalenessCheck prints every reading and returns stale-mechanism
// errors.
//
// Newly stale mechanisms trigger one email. Disabled continuous backup
// skips the FoundationDB metric, matching restore-drill behavior.
//
//	nil
func RunBackupStalenessCheck(ctx context.Context, cfg *config.Config, out io.Writer) error {
	if err := requireBackupStalenessConfig(ctx, cfg); err != nil {
		return err
	}

	metrics, writeErr := measureBackupStaleness(ctx, cfg, out)

	return backupStalenessVerdict(ctx, metrics, writeErr)
}

func requireBackupStalenessConfig(ctx context.Context, cfg *config.Config) error {
	if cfg.BackupS3Endpoint == "" || cfg.BackupS3AccessKey == "" || cfg.BackupS3SecretKey == "" {
		err := errStalenessCheckObjectStoreConfigurationIsIncomplete
		telemetry.L(ctx).ErrorContext(
			ctx,
			"backup.staleness.failed",
			slog.String("err", err.Error()),
		)

		return err
	}

	return nil
}

func measureBackupStaleness(
	ctx context.Context,
	cfg *config.Config,
	out io.Writer,
) ([]backupStalenessMetric, error) {
	logger := telemetry.L(ctx)
	s3Client := newBackupS3Client(cfg)
	logger.InfoContext(ctx, "backup.staleness.start", slog.String("bucket", cfg.BackupS3BucketMain))

	// Serial probes can take substantial time. Each probe reads its own
	// comparison clock to avoid falsely rejecting later healthy timestamps
	// against an outdated start-of-run clock.
	metrics := []backupStalenessMetric{
		markerStalenessMetric(
			ctx,
			cfg,
			s3Client,
			backupStalenessRehearsalName,
			opsNow().UTC(),
			backupStalenessThreshold(cfg.BackupStalenessRehearsalMaxSeconds),
		),
	}
	if cfg.BackupFDBContinuous {
		metrics = append(metrics, fdbStalenessMetric(ctx, cfg, s3Client, opsNow().UTC()))
	} else {
		logger.WarnContext(
			ctx,
			"backup.staleness.metric_skipped",
			slog.String("metric", backupStalenessFDBName),
			slog.String("reason", "TACK_BACKUP_FDB_CONTINUOUS is false"),
		)
	}

	// Historical successes date unreadable metrics until their thresholds
	// expire, avoiding false alarms during brief outages (TACK-515).
	metrics = rememberBackupStalenessReadings(ctx, cfg, metrics, opsNow().UTC())

	// Output failure must not prevent logging or alarm transitions. The final
	// verdict returns this failure only when every mechanism remains fresh.
	var writeErr error
	if _, err := io.WriteString(out, backupStalenessReport(metrics)); err != nil {
		writeErr = fmt.Errorf("write staleness report: %w", err)
		logger.ErrorContext(ctx, "backup.staleness.failed", slog.String("err", writeErr.Error()))
	}

	logBackupStalenessMetrics(ctx, metrics)

	// Fresh readings clear recovered alarms. Mail failure does not alter the
	// staleness verdict.
	alarmBackupStalenessTransitions(ctx, cfg, s3Client, metrics)

	return metrics, writeErr
}

func backupStalenessVerdict(
	ctx context.Context,
	metrics []backupStalenessMetric,
	writeErr error,
) error {
	logger := telemetry.L(ctx)
	stale := staleBackupStalenessMetrics(metrics)
	if len(stale) > 0 {
		err := &opsError{
			message: fmt.Sprintf(
				"staleness-check: %d backup mechanism(s) past threshold: %s",
				len(stale),
				strings.Join(stale, ", "),
			),
		}
		logger.ErrorContext(ctx, "backup.staleness.stale", slog.String("err", err.Error()))

		return err
	}

	if writeErr != nil {
		return writeErr
	}

	logger.InfoContext(ctx, "backup.staleness.ok", slog.Int("metric_count", len(metrics)))

	return nil
}

// logBackupStalenessMetrics records all readings in one event independently
// of email delivery or readership.
func logBackupStalenessMetrics(ctx context.Context, metrics []backupStalenessMetric) {
	readings := make([]string, 0, len(metrics))
	for _, metric := range metrics {
		readings = append(
			readings,
			fmt.Sprintf(
				"%s age=%s threshold=%s %s",
				metric.Name,
				backupStalenessAgeField(metric),
				backupStalenessSeconds(metric.Threshold),
				metric.verdict(),
			),
		)
	}

	telemetry.L(ctx).InfoContext(ctx, "backup.staleness.metrics", slog.Any("readings", readings))
}
