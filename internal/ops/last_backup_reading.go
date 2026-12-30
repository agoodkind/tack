// Local last-reading records preserve each mechanism's observed success and
// observation time during store or probe outages (TACK-515). Unreadable readings
// become stale only after age exceeds the threshold, unless this guest never
// observed success. The cache must remain local because shared alarm state
// depends on the unavailable object store.

package ops

import (
	"context"
	"log/slog"
	"time"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

// backupLastReadingFile identifies cached successes under the backup root.
const backupLastReadingFile = "staleness-last-reading.json"

// backupLastReading records success time and this guest's observation time.
type backupLastReading struct {
	SucceededAt time.Time `json:"succeeded_at"`
	ReadAt      time.Time `json:"read_at"`
}

// backupLastReadings indexes cached observations by metric name.
type backupLastReadings struct {
	Readings map[string]backupLastReading `json:"readings"`
}

// rememberBackupStalenessReadings records current successes, removes successes
// that the store explicitly denies, and dates unreadable metrics from cache.
// Already dated metrics retain the age that their probe calculated.
func rememberBackupStalenessReadings(
	ctx context.Context,
	cfg *config.Config,
	metrics []backupStalenessMetric,
	now time.Time,
) []backupStalenessMetric {
	record := loadBackupLastReadings(ctx, cfg)

	remembered := make([]backupStalenessMetric, 0, len(metrics))
	for _, metric := range metrics {
		last, found := record.Readings[metric.Name]
		switch {
		case metric.Unknown == backupStalenessAgeKnown:
			record.Readings[metric.Name] = backupLastReading{SucceededAt: metric.At, ReadAt: now}
		case metric.Unknown == backupStalenessNeverRecorded:
			delete(record.Readings, metric.Name)
		case found && !metric.AgeKnown:
			metric = rememberedBackupStalenessMetric(ctx, metric, last, now)
		}

		remembered = append(remembered, metric)
	}

	saveBackupLastReadings(ctx, cfg, record)

	return remembered
}

// rememberedBackupStalenessMetric calculates age from the cached success
// while preserving the unreadable cause and failure detail for reporting.
func rememberedBackupStalenessMetric(
	ctx context.Context,
	metric backupStalenessMetric,
	last backupLastReading,
	now time.Time,
) backupStalenessMetric {
	metric.At = last.SucceededAt.UTC()
	metric.Age = backupStalenessAge(now, last.SucceededAt)
	metric.AgeKnown = true
	metric.LastReadAt = last.ReadAt.UTC()
	metric.Detail = "unreadable, dated from the reading at " +
		last.ReadAt.UTC().Format(time.RFC3339) + ": " + metric.Detail
	telemetry.L(ctx).InfoContext(
		ctx,
		"backup.staleness.reading_remembered",
		slog.String("metric", metric.Name),
		slog.Time("succeeded_at", metric.At),
		slog.Time("read_at", metric.LastReadAt),
		slog.Bool("stale", metric.stale()),
	)

	return metric
}
