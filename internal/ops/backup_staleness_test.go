package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/internal/config"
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

// TestFDBRestorablePointFromStatus reads the restorable point out of the real
// `fdbbackup status` text of the pinned FoundationDB release, and refuses the
// output of a backup that has no restorable point yet.
func TestFDBRestorablePointFromStatus(t *testing.T) {
	ctx := context.Background()
	point, err := fdbRestorablePointFromStatus(ctx, fdbStatusRestorable)
	if err != nil {
		t.Fatalf("fdbRestorablePointFromStatus: %v", err)
	}

	want := time.Date(2026, 8, 30, 1, 7, 23, 0, time.UTC)
	if !point.At.Equal(want) {
		t.Fatalf("restorable point = %s, want %s", point.At.UTC(), want)
	}

	// The version is read beside the timestamp, because a restore after a
	// total loss names the version and nothing else can convert the moment.
	if point.Version != 100720665 {
		t.Fatalf("version = %d, want 100720665", point.Version)
	}

	if _, err := fdbRestorablePointFromStatus(
		ctx,
		"The backup is restorable but continuing\n Last complete log version and timestamp - not-a-version, 2026/08/30.01:07:23+0000\n",
	); err == nil {
		t.Fatal("an unparseable version must be an error, not a silent zero")
	}

	// A status that vouches for no restorable point is told apart from one
	// that could not be parsed, because the mail says different things about
	// each: nothing exists to restore from, versus nothing could be read.
	if _, err := fdbRestorablePointFromStatus(ctx, fdbStatusNotYetRestorable); !errors.Is(
		err,
		errFDBNoRestorablePoint,
	) {
		t.Fatalf(
			"a backup whose first snapshot has not finished has no restorable point, got %v",
			err,
		)
	}

	if _, err := fdbRestorablePointFromStatus(
		ctx,
		"The backup on tag `default' is not restorable.\n",
	); !errors.Is(err, errFDBNoRestorablePoint) {
		t.Fatalf("a status that denies restorability must not be read as restorable, got %v", err)
	}

	if _, err := fdbRestorablePointFromStatus(
		ctx,
		"The backup is restorable but continuing\n Last complete log version and timestamp - 5, not-a-timestamp\n",
	); err == nil ||
		errors.Is(err, errFDBNoRestorablePoint) {
		t.Fatalf(
			"an unparseable timestamp must be an error of its own, not a silent success, got %v",
			err,
		)
	}

	// The word alone appears in destination URLs and tag names, so a backup
	// that is merely writing to a bucket named for restorability must not be
	// able to vouch for itself and report its advancing log timestamp.
	inProgressToNamedURL := "The backup on tag `default' is in progress to " +
		"blobstore://key@host/restorable-backups?bucket=restorable-backups\n" +
		" Last complete log version and timestamp        - 100720665, 2026/08/30.01:07:23+0000\n"
	if _, err := fdbRestorablePointFromStatus(ctx, inProgressToNamedURL); err == nil {
		t.Fatal("an in-progress backup whose URL contains the word must not read as restorable")
	}
}

// TestRunBackupStalenessCheckRequiresObjectStoreConfig proves the command
// refuses to report anything when it has no object store to read, rather than
// reporting every mechanism as unmeasurable.
func TestRunBackupStalenessCheckRequiresObjectStoreConfig(t *testing.T) {
	var out bytes.Buffer
	err := RunBackupStalenessCheck(context.Background(), &config.Config{}, &out)
	if err == nil {
		t.Fatal("staleness-check must refuse to run without object-store credentials")
	}

	if !strings.Contains(err.Error(), "TACK_BACKUP_S3_ENDPOINT") {
		t.Fatalf("error must name the missing settings, got: %v", err)
	}

	if out.Len() != 0 {
		t.Fatalf("no report may be printed when the check cannot run: %q", out.String())
	}
}

// TestRunBackupStalenessCheckReportsUnreachableStoreAsStale runs the whole
// command against an object store that refuses connections, the shape of a
// host where every backup mechanism is unmeasurable. Every metric must report
// unknown, the report must still reach the caller's writer (the alert mail is
// built from it), and the command must exit nonzero.
func TestRunBackupStalenessCheckReportsUnreachableStoreAsStale(t *testing.T) {
	nowFunc = func() time.Time { return time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { nowFunc = time.Now })
	backupS3Attempts(t, 1)

	cfg := &config.Config{
		BackupS3Endpoint:                   "http://127.0.0.1:1",
		BackupS3AccessKey:                  "test-access", // gitleaks:allow test placeholder
		BackupS3SecretKey:                  "test-secret", // gitleaks:allow test placeholder
		BackupS3Region:                     "us-east-1",
		BackupS3BucketMain:                 "tack-backups",
		BackupFDBContinuous:                false,
		BackupStalenessRehearsalMaxSeconds: 691200,
		BackupStalenessFDBMaxSeconds:       7200,
	}
	var out bytes.Buffer
	err := RunBackupStalenessCheck(context.Background(), cfg, &out)
	if err == nil {
		t.Fatal("unmeasurable backups must exit nonzero")
	}

	report := out.String()

	if !strings.Contains(report, backupStalenessRehearsalName) {
		t.Errorf("report is missing the %s line:\n%s", backupStalenessRehearsalName, report)
	}

	if !strings.Contains(err.Error(), backupStalenessRehearsalName) {
		t.Errorf("error is missing the stale mechanism %s: %v", backupStalenessRehearsalName, err)
	}

	if strings.Contains(report, backupStalenessFDBName) {
		t.Errorf(
			"the FoundationDB metric must be skipped when continuous backup is off:\n%s",
			report,
		)
	}

	if strings.Count(report, "STALE") != 1 || strings.Contains(report, "FRESH") {
		t.Errorf("every unmeasurable mechanism must read STALE:\n%s", report)
	}

	if strings.Count(report, "age=unknown") != 1 {
		t.Errorf("every unmeasurable mechanism must report an unknown age:\n%s", report)
	}
}
