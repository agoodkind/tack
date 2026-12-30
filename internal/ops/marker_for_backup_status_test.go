package ops

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// TestBackupStatusMarkerRoundTrip checks the production writer and reader
// against stored bytes, object keys, and operator-readable JSON fields.
func TestBackupStatusMarkerRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := newBackupTestStore(t, nil)
	at := time.Date(2026, 8, 29, 3, 30, 0, 0, time.UTC)

	if err := writeBackupStatusMarker(
		ctx,
		store.putBytes,
		backupStalenessRehearsalName,
		at,
		"restore drill rt20260829T033000Z passed: fdb",
	); err != nil {
		t.Fatalf("writeBackupStatusMarker: %v", err)
	}

	body, ok := store.object("backup-status/rehearsal.json")
	if !ok {
		t.Fatal("the writer did not create the expected marker key")
	}

	wantBody := `{"at":"2026-08-29T03:30:00Z","detail":"restore drill rt20260829T033000Z passed: fdb"}`
	if string(body) != wantBody {
		t.Fatalf("marker body mismatch:\n got=%s\nwant=%s", body, wantBody)
	}

	marker, found, err := readBackupStatusMarker(ctx, store.getBytes, backupStalenessRehearsalName)
	if err != nil {
		t.Fatalf("readBackupStatusMarker: %v", err)
	}

	if !found {
		t.Fatal("the reader did not find the newly written marker")
	}

	if !marker.At.Equal(at) {
		t.Fatalf("marker at = %s, want %s", marker.At, at)
	}

	if !strings.Contains(marker.Detail, "passed: fdb") {
		t.Fatalf("marker detail = %q", marker.Detail)
	}
}

// TestBackupStatusMarkerStoresUTC checks absolute UTC storage and equivalent
// instants when the writer uses another time zone.
func TestBackupStatusMarkerStoresUTC(t *testing.T) {
	ctx := context.Background()
	store := newBackupTestStore(t, nil)
	zone := time.FixedZone("PDT", -7*60*60)
	at := time.Date(2026, 8, 29, 3, 30, 0, 0, zone)

	if err := writeBackupStatusMarker(
		ctx,
		store.putBytes,
		backupStalenessRehearsalName,
		at,
		"restore drill passed",
	); err != nil {
		t.Fatalf("writeBackupStatusMarker: %v", err)
	}

	stored, _ := store.object("backup-status/rehearsal.json")
	body := string(stored)
	if !strings.Contains(body, `"at":"2026-08-29T10:30:00Z"`) {
		t.Fatalf("marker must store UTC, got %s", body)
	}

	marker, found, err := readBackupStatusMarker(ctx, store.getBytes, backupStalenessRehearsalName)
	if err != nil || !found {
		t.Fatalf("readBackupStatusMarker: %v found=%v", err, found)
	}

	if !marker.At.Equal(at) {
		t.Fatalf("marker at = %s, want the same instant as %s", marker.At, at)
	}
}

// TestReadBackupStatusMarkerAbsent checks an absent marker without a read
// error or a zero-time success claim.
func TestReadBackupStatusMarkerAbsent(t *testing.T) {
	marker, found, err := readBackupStatusMarker(
		context.Background(),
		newBackupTestStore(t, nil).getBytes,
		backupStalenessRehearsalName,
	)
	if err != nil {
		t.Fatalf("a missing marker is a state, not an error: %v", err)
	}

	if found {
		t.Fatal("the reader must not find an absent marker")
	}

	if !marker.At.IsZero() {
		t.Fatalf("an absent marker must not include a timestamp: %s", marker.At)
	}
}

// TestReadBackupStatusMarkerRejectsUndatedMarker checks that valid JSON
// without a timestamp fails instead of indicating success at the zero time.
func TestReadBackupStatusMarkerRejectsUndatedMarker(t *testing.T) {
	store := newBackupTestStore(t, nil)
	store.put(backupStatusKey(backupStalenessRehearsalName), []byte(`{"detail":"no timestamp"}`))

	if _, found, err := readBackupStatusMarker(
		context.Background(),
		store.getBytes,
		backupStalenessRehearsalName,
	); err == nil || found {
		t.Fatalf("an undated marker must be an error, got found=%v err=%v", found, err)
	}
}

// TestGetObjectBytesRefusesAnOversizedObject checks bounded memory reads at
// and above the limit. Hostile or corrupt markers must not exhaust the checker.
func TestGetObjectBytesRefusesAnOversizedObject(t *testing.T) {
	ctx := context.Background()
	const key = "backup-status/oversized.json"
	oversized := bytes.Repeat([]byte("x"), smallObjectMaxBytes+1)
	atLimit := bytes.Repeat([]byte("y"), smallObjectMaxBytes)

	store := newBackupTestStore(
		t,
		map[string][]byte{
			key:               oversized,
			"backup-status/2": atLimit,
		},
	)
	client, cfg := store.client, store.config()

	if _, err := getObjectBytes(ctx, client, cfg.BackupS3BucketMain, key); err == nil {
		t.Fatal("an object above the memory limit must fail")
	} else if !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("the error must identify the limit, got: %v", err)
	}

	body, err := getObjectBytes(ctx, client, cfg.BackupS3BucketMain, "backup-status/2")
	if err != nil {
		t.Fatalf("an object exactly at the limit must remain readable: %v", err)
	}

	if len(body) != smallObjectMaxBytes {
		t.Fatalf("read %d bytes, want %d", len(body), smallObjectMaxBytes)
	}
}

// TestBackupStatusKey checks shared object keys for writers and readers.
func TestBackupStatusKey(t *testing.T) {
	if got := backupStatusKey(backupStalenessRehearsalName); got != "backup-status/rehearsal.json" {
		t.Errorf(
			"backupStatusKey(%q) = %q, want %q",
			backupStalenessRehearsalName,
			got,
			"backup-status/rehearsal.json",
		)
	}
}
