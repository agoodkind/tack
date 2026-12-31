package ops

import (
	"context"
	"testing"
	"time"
)

// fdbStatusRestorable is `fdbbackup status` output captured verbatim from a
// live foundationdb 7.4.6 continuous backup on 2026-08-30, the steady state the
// production session runs in.
const fdbStatusRestorable = "The backup on tag `default' is restorable but continuing to file:///var/fdb/backups/backup-2026-08-30-01-05-43.994468.\n" +
	"BackupUID: 32d0e1787333ae5acb80042744bc3bf1\n" +
	"BackupURL: file:///var/fdb/backups/backup-2026-08-30-01-05-43.994468\n" +
	"Snapshot interval is 60 seconds.  Current snapshot progress target is 80.60% (>100% means the snapshot is supposed to be done)\n" +
	"\n" +
	"Details:\n" +
	" LogBytes written - 0\n" +
	" RangeBytes written - 413\n" +
	" Last complete log version and timestamp        - 100720665, 2026/08/30.01:07:23+0000\n" +
	" Last complete snapshot version and timestamp   - 56869908, 2026/08/30.01:06:39+0000\n" +
	" Current Snapshot start version and timestamp   - 62454655, 2026/08/30.01:06:46+0000\n" +
	" Expected snapshot end version and timestamp    - 122454655, 2026/08/30.01:07:45+0000\n" +
	" Backup supposed to stop at next snapshot completion - No\n"

// fdbStatusNotYetRestorable is the same command's output captured from the same
// session before its first snapshot finished, when no restore is possible yet.
const fdbStatusNotYetRestorable = "The backup on tag `default' is in progress to file:///var/fdb/backups/backup-2026-08-30-01-05-43.994468.\n" +
	"BackupUID: 32d0e1787333ae5acb80042744bc3bf1\n" +
	"BackupURL: file:///var/fdb/backups/backup-2026-08-30-01-05-43.994468\n" +
	"Snapshot interval is 60 seconds.  The initial snapshot is still running.\n" +
	"\n" +
	"Details:\n" +
	" LogBytes written - 0\n" +
	" RangeBytes written - 174\n" +
	" Last complete log version and timestamp        - 720665, 2026/08/30.01:05:43+0000\n" +
	" Backup supposed to stop at next snapshot completion - No\n"

// TestBackupStalenessClassification covers the verdict every alert acts on: a
// mechanism inside its window is fresh, one exactly at the threshold is still
// fresh, and one past it is stale.
func TestBackupStalenessClassification(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	threshold := 36 * time.Hour

	tests := []struct {
		name      string
		at        time.Time
		wantStale bool
	}{
		{name: "fresh", at: now.Add(-3 * time.Hour), wantStale: false},
		{name: "at threshold", at: now.Add(-threshold), wantStale: false},
		{name: "one second past threshold", at: now.Add(-threshold - time.Second), wantStale: true},
		{name: "long past threshold", at: now.Add(-30 * 24 * time.Hour), wantStale: true},
	}
	for _, test := range tests {
		t.Run(
			test.name,
			func(t *testing.T) {
				metric := knownBackupStalenessMetric(
					ctx,
					backupStalenessRehearsalName,
					now,
					test.at,
					threshold,
					"run",
				)
				if metric.stale() != test.wantStale {
					t.Fatalf(
						"stale() = %v for age %s against threshold %s, want %v",
						metric.stale(),
						metric.Age,
						threshold,
						test.wantStale,
					)
				}

				wantVerdict := "FRESH"
				if test.wantStale {
					wantVerdict = "STALE"
				}

				if metric.verdict() != wantVerdict {
					t.Fatalf("verdict() = %q, want %q", metric.verdict(), wantVerdict)
				}
			},
		)
	}
}

// TestUnknownAgeIsStale locks the rule the whole alert rests on: a mechanism
// with no datable success is stale, not fresh. A silently empty backup is the
// incident this check exists to catch, so an absent marker must never read as
// a success.
func TestUnknownAgeIsStale(t *testing.T) {
	metric := unknownBackupStalenessMetric(
		"rehearsal",
		8*24*time.Hour,
		backupStalenessNeverRecorded,
		"no marker in tack-backups",
	)
	if !metric.stale() {
		t.Fatal("a metric with no known age must be stale")
	}

	if metric.verdict() != "STALE" {
		t.Fatalf("verdict() = %q, want STALE", metric.verdict())
	}

	if got := backupStalenessAgeField(metric); got != "unknown" {
		t.Fatalf("age field = %q, want unknown", got)
	}
}

// TestBackupStalenessAgeFloorsAtZero proves the tolerated clock skew reads as
// brand new rather than as a negative age. Only skew inside the tolerance
// reaches this helper; a larger lead is refused before an age is taken.
func TestBackupStalenessAgeFloorsAtZero(t *testing.T) {
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	if got := backupStalenessAge(now, now.Add(-90*time.Second)); got != 90*time.Second {
		t.Fatalf("age = %s, want 90s", got)
	}

	if got := backupStalenessAge(now, now.Add(backupStalenessFutureTolerance)); got != 0 {
		t.Fatalf("age of a tolerated future timestamp = %s, want 0", got)
	}
}
