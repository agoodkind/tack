// Backup staleness classification compares success ages against configured
// thresholds and formats readings. Probes supply timestamps; these functions
// do not read the object store, cluster, or clock.

package ops

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/core/telemetry"
)

const (
	// backupStalenessRehearsalName identifies restore drill success.
	backupStalenessRehearsalName = "rehearsal"
	// backupStalenessFDBName identifies the continuous backup's restorable point.
	backupStalenessFDBName = "fdb-restorable"
)

// backupStalenessFutureTolerance permits small clock differences between
// checking hosts, object-store records, and database timestamps. Larger future
// timestamps cannot establish recent success and may indicate corruption.
const backupStalenessFutureTolerance = 5 * time.Minute

// backupStalenessMetric records freshness and its evidence. At records the
// last success in UTC or zero for unknown age. Unknown records the failure
// cause even when a historical reading supplies a known age. LastReadAt dates
// that historical observation.
type backupStalenessMetric struct {
	Name       string
	At         time.Time
	Age        time.Duration
	AgeKnown   bool
	Unknown    backupStalenessUnknownCause
	Threshold  time.Duration
	Detail     string
	LastReadAt time.Time //exhaustruct:optional
}

// stale reports an unknown age or an age above the threshold. Unknown ages
// cannot demonstrate a recent success.
func (m backupStalenessMetric) stale() bool {
	if !m.AgeKnown {
		return true
	}

	return m.Age > m.Threshold
}

// verdict returns the metric's report label.
func (m backupStalenessMetric) verdict() string {
	if m.stale() {
		return "STALE"
	}

	return "FRESH"
}

// knownBackupStalenessMetric validates every datable success timestamp against
// future skew before calculating age. Timestamps beyond tolerance become
// unreadable and stale instead of remaining artificially fresh until that time.
func knownBackupStalenessMetric(
	ctx context.Context,
	name string,
	now time.Time,
	timestamp time.Time,
	threshold time.Duration,
	detail string,
) backupStalenessMetric {
	if lead := timestamp.Sub(now); lead > backupStalenessFutureTolerance {
		telemetry.L(ctx).ErrorContext(
			ctx,
			"backup.staleness.timestamp_implausible",
			slog.String("metric", name),
			slog.Time("at", timestamp.UTC()),
			slog.Time("now", now.UTC()),
			slog.String("lead", backupStalenessSeconds(lead)),
			slog.String("tolerance", backupStalenessSeconds(backupStalenessFutureTolerance)),
		)

		return unknownBackupStalenessMetric(
			name,
			threshold,
			backupStalenessUnreadable,
			implausibleFutureDetail(timestamp, lead, detail),
		)
	}

	return backupStalenessMetric{
		Name:      name,
		At:        timestamp.UTC(),
		Age:       backupStalenessAge(now, timestamp),
		AgeKnown:  true,
		Unknown:   backupStalenessAgeKnown,
		Threshold: threshold,
		Detail:    detail,

		LastReadAt: time.Time{},
	}
}

// implausibleFutureDetail reports the rejected timestamp with its marker or
// run provenance to identify the incorrect clock.
func implausibleFutureDetail(at time.Time, lead time.Duration, provenance string) string {
	detail := fmt.Sprintf(
		"success timestamp %s is %s in the future, past the %s clock-skew tolerance",
		at.UTC().Format(time.RFC3339),
		backupStalenessSeconds(lead),
		backupStalenessSeconds(backupStalenessFutureTolerance),
	)
	if provenance == "" {
		return detail
	}

	return detail + ": " + provenance
}

// unknownBackupStalenessMetric records an undatable success with a cause and
// actionable diagnostic detail.
func unknownBackupStalenessMetric(
	name string,
	threshold time.Duration,
	cause backupStalenessUnknownCause,
	detail string,
) backupStalenessMetric {
	return backupStalenessMetric{
		Name:      name,
		At:        time.Time{},
		Age:       0,
		AgeKnown:  false,
		Unknown:   cause,
		Threshold: threshold,
		Detail:    detail,

		LastReadAt: time.Time{},
	}
}

// backupStalenessAge floors accepted clock skew at zero. Timestamp validation
// rejects larger future leads before calculating age.
func backupStalenessAge(now, at time.Time) time.Duration {
	age := now.Sub(at)
	if age < 0 {
		return 0
	}

	return age
}

// backupStalenessThreshold converts configured seconds to a duration.
func backupStalenessThreshold(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}
