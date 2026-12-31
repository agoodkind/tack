package ops

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestMarkerStalenessMetricRefusesAFutureMarker drives the marker leg through
// the real object-store client against markers dated ahead of the checking
// host's clock. A marker is JSON another process wrote, so ordinary skew still
// dates a success, while a lead past the tolerance is refused: trusting it
// would pin the mechanism at a zero age and report FRESH against every
// threshold for as long as that marker stands, however dead the cluster is.
func TestMarkerStalenessMetricRefusesAFutureMarker(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	threshold := 30 * time.Minute

	tests := []struct {
		name         string
		at           time.Time
		wantStale    bool
		wantAgeKnown bool
	}{
		{
			name:         "observed ten minutes ago",
			at:           now.Add(-10 * time.Minute),
			wantStale:    false,
			wantAgeKnown: true,
		},
		{
			name:         "at the skew tolerance",
			at:           now.Add(backupStalenessFutureTolerance),
			wantStale:    false,
			wantAgeKnown: true,
		},
		{
			name:         "one second past the skew tolerance",
			at:           now.Add(backupStalenessFutureTolerance + time.Second),
			wantStale:    true,
			wantAgeKnown: false,
		},
		{
			name:         "clock jumped to 2099",
			at:           time.Date(2099, 12, 31, 23, 59, 59, 0, time.UTC),
			wantStale:    true,
			wantAgeKnown: false,
		},
	}
	for _, test := range tests {
		t.Run(
			test.name,
			func(t *testing.T) {
				body, err := json.Marshal(backupStatusMarker{
					At:     test.at,
					Detail: "0 dead nodes, 0 under-replicated tablets",
				})
				if err != nil {
					t.Fatalf("marshal marker: %v", err)
				}

				store := newBackupTestStore(
					t,
					map[string][]byte{
						backupStatusKey(backupStalenessRehearsalName): body,
					},
				)
				s3Client, cfg := store.client, store.config()

				metric := markerStalenessMetric(
					ctx,
					cfg,
					s3Client,
					backupStalenessRehearsalName,
					now,
					threshold,
				)

				if metric.stale() != test.wantStale {
					t.Fatalf(
						"stale() = %v, want %v (age field %q, detail %q)",
						metric.stale(),
						test.wantStale,
						backupStalenessAgeField(metric),
						metric.Detail,
					)
				}

				if metric.AgeKnown != test.wantAgeKnown {
					t.Fatalf("AgeKnown = %v, want %v", metric.AgeKnown, test.wantAgeKnown)
				}

				if test.wantAgeKnown {
					return
				}

				if got := backupStalenessAgeField(metric); got != "unknown" {
					t.Fatalf("age field = %q, want unknown", got)
				}

				if !strings.Contains(metric.Detail, "in the future, past the") {
					t.Fatalf(
						"the report must say why the timestamp was refused, got %q",
						metric.Detail,
					)
				}
			},
		)
	}
}

// TestBackupStalenessReport pins the text the alert mail carries: one line per
// mechanism naming its age, threshold, verdict, and provenance.
func TestBackupStalenessReport(t *testing.T) {
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	report := backupStalenessReport([]backupStalenessMetric{
		knownBackupStalenessMetric(
			context.Background(),
			backupStalenessFDBName,
			now,
			now.Add(-2*time.Hour),
			36*time.Hour,
			"restorable through 2026-08-29T10:00:00Z",
		),
		unknownBackupStalenessMetric(
			backupStalenessRehearsalName,
			8*24*time.Hour,
			backupStalenessNeverRecorded,
			"no backup-status/rehearsal.json in tack-backups",
		),
	})
	want := "fdb-restorable age=7200s threshold=129600s FRESH restorable through 2026-08-29T10:00:00Z\n" +
		"rehearsal      age=unknown threshold=691200s STALE no backup-status/rehearsal.json in tack-backups\n"
	if report != want {
		t.Fatalf("report mismatch:\n got=%q\nwant=%q", report, want)
	}
}

// TestBackupStalenessReportKeepsOneLinePerMetric proves a detail carrying an
// error string with newlines cannot split a metric across lines, because the
// alert mail is read one line per mechanism.
func TestBackupStalenessReportKeepsOneLinePerMetric(t *testing.T) {
	report := backupStalenessReport([]backupStalenessMetric{
		unknownBackupStalenessMetric(
			backupStalenessRehearsalName,
			time.Hour,
			backupStalenessUnreadable,
			"reading marker failed: operation error S3: GetObject,\n\texceeded maximum number of attempts",
		),
	})
	if strings.Count(report, "\n") != 1 {
		t.Fatalf("report must be one line:\n%q", report)
	}

	if !strings.HasSuffix(report, "exceeded maximum number of attempts\n") {
		t.Fatalf("report lost the detail:\n%q", report)
	}
}

// TestStaleBackupStalenessMetrics names only the mechanisms past threshold, in
// report order, because that list becomes the command's error.
func TestStaleBackupStalenessMetrics(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	stale := staleBackupStalenessMetrics([]backupStalenessMetric{
		knownBackupStalenessMetric(ctx, "a", now, now.Add(-time.Hour), 2*time.Hour, ""),
		unknownBackupStalenessMetric("b", time.Hour, backupStalenessUnreadable, ""),
		knownBackupStalenessMetric(ctx, "c", now, now.Add(-3*time.Hour), 2*time.Hour, ""),
	})
	if strings.Join(stale, ",") != "b,c" {
		t.Fatalf("stale = %v, want [b c]", stale)
	}
}
