package ops

import (
	"context"
	"errors"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

// markerStalenessMetric dates success from a marker. Absent markers cannot
// establish a prior success and count as stale.
func markerStalenessMetric(
	ctx context.Context,
	cfg *config.Config,
	s3Client *s3.Client,
	name string,
	now time.Time,
	threshold time.Duration,
) backupStalenessMetric {
	marker, found, err := readBackupStatusMarker(
		ctx,
		func(key string) ([]byte, error) {
			return getObjectBytes(ctx, s3Client, cfg.BackupS3BucketMain, key)
		},
		name,
	)
	if err != nil {
		return unknownBackupStalenessMetric(
			name,
			threshold,
			backupStoreReadCause(err),
			"reading "+backupStatusKey(name)+" failed: "+err.Error(),
		)
	}

	if !found {
		return unknownBackupStalenessMetric(
			name,
			threshold,
			backupStalenessNeverRecorded,
			"no "+backupStatusKey(name)+" in "+cfg.BackupS3BucketMain,
		)
	}

	return knownBackupStalenessMetric(ctx, name, now, marker.At, threshold, marker.Detail)
}

// fdbStalenessMetric dates continuous backup from its restorable point and
// records the version-time pair for recovery after source-cluster loss
// (TACK-468). Disabled continuous backup skips Docker client and container
// creation for this metric.
func fdbStalenessMetric(
	ctx context.Context,
	cfg *config.Config,
	s3Client *s3.Client,
	now time.Time,
) backupStalenessMetric {
	logger := telemetry.L(ctx)
	threshold := backupStalenessThreshold(cfg.BackupStalenessFDBMaxSeconds)
	cli, err := newDockerClient(ctx)
	if err != nil {
		return unknownBackupStalenessMetric(
			backupStalenessFDBName,
			threshold,
			backupStalenessUnreadable,
			"docker client unavailable: "+redactSecret(cfg, err.Error()),
		)
	}
	defer cli.Close()

	status, err := fdbBackupStatusText(
		ctx,
		&backupCtx{
			Cfg:     cfg,
			Cli:     cli,
			Log:     logger,
			RunID:   "",
			DestDir: "",
		},
	)
	if err != nil {
		return unknownBackupStalenessMetric(
			backupStalenessFDBName,
			threshold,
			backupStalenessUnreadable,
			"fdbbackup status failed: "+redactSecret(cfg, err.Error()),
		)
	}

	point, err := fdbRestorablePointFromStatus(ctx, status)
	if errors.Is(err, errFDBNoRestorablePoint) {
		return unknownBackupStalenessMetric(
			backupStalenessFDBName,
			threshold,
			backupStalenessNeverRecorded,
			redactSecret(cfg, err.Error()),
		)
	}

	if err != nil {
		return unknownBackupStalenessMetric(
			backupStalenessFDBName,
			threshold,
			backupStalenessUnreadable,
			redactSecret(cfg, err.Error()),
		)
	}

	// Log-write failure does not invalidate the real observed restorable point.
	// The writer logs its error; rejecting this metric would falsely alarm.
	_ = appendFDBRestorablePoint(
		ctx,
		fdbVersionLogGetter(ctx, s3Client, cfg.BackupS3BucketMain),
		func(key string, body []byte) error {
			return putObjectBytes(ctx, s3Client, cfg.BackupS3BucketMain, key, body)
		},
		point,
	)

	return knownBackupStalenessMetric(
		ctx,
		backupStalenessFDBName,
		now,
		point.At,
		threshold,
		"restorable through "+point.At.UTC().Format(time.RFC3339),
	)
}
