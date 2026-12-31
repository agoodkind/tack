package ops

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/core/config"
)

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
