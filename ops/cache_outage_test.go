package ops

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestBackupAlarmCacheSuppressesDuplicatesDuringSharedOutage checks local
// caching of shared fault state before a subsequent shared read failure.
func TestBackupAlarmCacheSuppressesDuplicatesDuringSharedOutage(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 9, 6, 1, 25, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	owner := storedBackupStalenessConfig(t, store)
	deputy := storedDeputyBackupStalenessConfig(t, store)

	runStaleBackupStalenessCheck(t, owner)
	runStaleDeputyCheck(t, deputy)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"shared state must suppress the deputy's duplicate email, sent %d total",
			len(captured.messages),
		)
	}

	cached, found := readBackupAlarmStateFile(t, deputy)
	if !found || len(cached.Alarmed) != 1 || cached.Generation != 1 {
		t.Fatalf(
			"the deputy must cache shared faults at the shared generation, found = %v state = %+v",
			found,
			cached,
		)
	}

	store.put(backupAlarmMemoryKey, bytes.Repeat([]byte("x"), smallObjectMaxBytes+1))
	logs := runStaleDeputyCheck(t, deputy)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"cached faults must suppress email during a shared read failure, sent %d total",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.alarm_memory_unreadable") ||
		!strings.Contains(logs, "msg=backup.staleness.alarm_held") {
		t.Fatalf("logs must report unreadable shared state and alarm suppression:\n%s", logs)
	}
}

// TestBackupStalenessAlarmWritesTheStoreOnTheRunAfterAFailedPut checks local
// recording at the old shared generation after a refused write. Restoring writer
// access must merge and upload that record without repeating the email.
func TestBackupStalenessAlarmWritesTheStoreOnTheRunAfterAFailedPut(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 9, 6, 1, 25, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	cfg := store.config()
	cfg.BackupRoot = t.TempDir()
	cfg.BackupStalenessRehearsalMaxSeconds = 691200
	cfg.BackupAlarmEmail = "backups@example.test"

	store.signAsReader(cfg)
	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"refused state writes must not prevent the first fault email, sent %d",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "level=ERROR msg=backup.staleness.alarm_memory_write_failed") ||
		!strings.Contains(logs, "AccessDenied") {
		t.Fatalf("the error log must include the refused write and its cause:\n%s", logs)
	}

	if _, found := readSharedBackupAlarmMemory(t, store); found {
		t.Fatal("a refused write must not create a shared state object")
	}

	file, found := readBackupAlarmStateFile(t, cfg)
	if !found || len(file.Alarmed) != 1 || file.Generation != 0 {
		t.Fatalf(
			"local state must record email at the previous shared generation, found = %v state = %+v",
			found,
			file,
		)
	}

	store.signAsWriter(cfg)
	runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"local state must suppress duplicate email on retry, sent %d total",
			len(captured.messages),
		)
	}

	shared, found := readSharedBackupAlarmMemory(t, store)
	if !found || len(shared.Alarmed) != 1 || shared.Generation != 1 {
		t.Fatalf(
			"retry must upload merged state at generation 1, found = %v state = %+v",
			found,
			shared,
		)
	}

	if file, _ := readBackupAlarmStateFile(t, cfg); file.Generation != 1 {
		t.Fatalf("local state must match the successful shared write, got %+v", file)
	}
}
