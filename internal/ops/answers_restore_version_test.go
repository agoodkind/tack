package ops

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"
	"time"
)

// widestFDBRestorablePoint produces a 20-character version and nanosecond
// timestamp for maximum encoded entry width.
func widestFDBRestorablePoint(i int) fdbRestorablePoint {
	base := time.Date(2026, 9, 18, 4, 0, 0, 999999999, time.UTC)

	return fdbRestorablePoint{
		Version: math.MinInt64 + int64(i),
		At:      base.Add(time.Duration(i) * time.Minute),
	}
}

// TestReadFDBVersionLogAbsent checks empty initial state without a read error.
func TestReadFDBVersionLogAbsent(t *testing.T) {
	log, err := readFDBVersionLog(
		context.Background(),
		newBackupTestStore(t, nil).versionLogGetter(),
	)
	if err != nil {
		t.Fatalf("an absent record is a state, not an error: %v", err)
	}

	if len(log.Points) != 0 {
		t.Fatalf("points = %d, want 0", len(log.Points))
	}
}

// TestRunBackupFDBRestoreVersionAnswersFromTheObjectStore checks the operator
// command without a surviving database cluster.
func TestRunBackupFDBRestoreVersionAnswersFromTheObjectStore(t *testing.T) {
	ctx := context.Background()
	base := time.Date(2026, 9, 18, 4, 0, 0, 0, time.UTC)
	store := newBackupTestStore(t, nil)
	recordFDBPoints(
		t,
		store,
		fdbRestorablePoint{Version: 100720665, At: base},
		fdbRestorablePoint{Version: 100999999, At: base.Add(10 * time.Minute)},
	)
	cfg := store.config()

	var out bytes.Buffer
	if err := RunBackupFDBRestoreVersion(ctx, cfg, base.Add(5*time.Minute), &out); err != nil {
		t.Fatalf("RunBackupFDBRestoreVersion: %v", err)
	}

	if !strings.Contains(out.String(), "restore to version 100720665") {
		t.Fatalf("output must identify the version before the target:\n%s", out.String())
	}

	if !strings.Contains(out.String(), "2026-09-18T04:00:00Z") {
		t.Fatalf("output must date the selected version:\n%s", out.String())
	}

	out.Reset()
	err := RunBackupFDBRestoreVersion(ctx, cfg, base.Add(-time.Hour), &out)
	if err == nil || !strings.Contains(err.Error(), "oldest recorded reading") {
		t.Fatalf("a moment before the record must fail with its bound, got %v", err)
	}
}

// TestRunBackupFDBRestoreVersionRefusesAnEmptyRecord checks rejection without
// printing a version when the store does not contain any readings.
func TestRunBackupFDBRestoreVersionRefusesAnEmptyRecord(t *testing.T) {
	cfg := newBackupTestStore(t, nil).config()
	var out bytes.Buffer

	err := RunBackupFDBRestoreVersion(context.Background(), cfg, time.Now(), &out)

	if err == nil || !strings.Contains(err.Error(), "does not contain readings") {
		t.Fatalf("an empty record must fail lookup, got %v", err)
	}

	if out.Len() != 0 {
		t.Fatalf("an empty record must not produce a version: %q", out.String())
	}
}
