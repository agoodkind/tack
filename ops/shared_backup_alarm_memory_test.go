package ops

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/core/config"
)

// storedDeputyBackupStalenessConfig configures a deputy with an audit ledger
// without recent primary activity. Only shared alarm state can suppress its
// duplicate fault email in these tests (TACK-484).
func storedDeputyBackupStalenessConfig(t *testing.T, store *backupTestStore) *config.Config {
	t.Helper()
	cfg := storedBackupStalenessConfig(t, store)
	cfg.BackupAlarmPrimaryService = primaryService
	cfg.BackupAlarmPrimaryWindowSeconds = 1500
	cfg.BackupAlarmPrimaryGraceSeconds = 90
	skipBackupAlarmGrace(t, func() {})
	installSystemLedger(t)

	return cfg
}

// sharedAlarmedBackupMetrics reads shared fault acceptance times and reports
// found=false when the state object does not exist.
func sharedAlarmedBackupMetrics(
	t *testing.T,
	store *backupTestStore,
) (alarmed map[string]time.Time, found bool) {
	t.Helper()
	body, ok := store.object(backupAlarmMemoryKey)
	if !ok {
		return nil, false
	}

	var state backupAlarmState
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode shared alarm memory %q: %v", body, err)
	}

	return state.Alarmed, true
}

// TestBackupAlarmSharedStateSuppressesDeputyDuplicateEmail checks shared
// acceptance timestamps and local caching after the owner's first fault email.
func TestBackupAlarmSharedStateSuppressesDeputyDuplicateEmail(t *testing.T) {
	now := time.Date(2026, 9, 6, 1, 25, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	owner := storedBackupStalenessConfig(t, store)
	deputy := storedDeputyBackupStalenessConfig(t, store)

	runStaleBackupStalenessCheck(t, owner)
	if len(captured.messages) != 1 {
		t.Fatalf("the owner must email the fault once, sent %d", len(captured.messages))
	}

	shared, found := sharedAlarmedBackupMetrics(t, store)
	if !found || len(shared) != 1 {
		t.Fatalf(
			"shared state must record the accepted email, found = %v state = %v",
			found,
			shared,
		)
	}

	if !shared[backupStalenessRehearsalName].Equal(now) {
		t.Errorf(
			"store memory dates %s at %s, want the accept time %s",
			backupStalenessRehearsalName,
			shared[backupStalenessRehearsalName],
			now,
		)
	}

	logs := runStaleDeputyCheck(t, deputy)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"shared owner state must suppress duplicate deputy email, sent %d total",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.alarm_held") {
		t.Fatalf("the deputy must log alarm suppression:\n%s", logs)
	}

	cached, found := readBackupAlarmStateFile(t, deputy)
	if !found || len(cached.Alarmed) != 1 || cached.Generation != 1 {
		t.Fatalf(
			"the deputy must cache shared faults at the shared generation, found = %v state = %+v",
			found,
			cached,
		)
	}
}

// TestBackupAlarmSharedStateSuppressesOwnerDuplicateEmail checks that owner
// recovery after a deputy email does not produce a duplicate fault email.
func TestBackupAlarmSharedStateSuppressesOwnerDuplicateEmail(t *testing.T) {
	now := time.Date(2026, 9, 6, 1, 25, 48, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	deputy := storedDeputyBackupStalenessConfig(t, store)
	owner := storedBackupStalenessConfig(t, store)

	logs := runStaleDeputyCheck(t, deputy)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"the deputy must email once without a recent primary run, sent %d",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_not_seen") {
		t.Fatalf("the deputy must log missing primary activity:\n%s", logs)
	}

	if shared, found := sharedAlarmedBackupMetrics(t, store); !found || len(shared) != 1 {
		t.Fatalf(
			"shared state must record the deputy's email, found = %v state = %v",
			found,
			shared,
		)
	}

	fixBackupStalenessClock(t, now.Add(4*time.Minute+16*time.Second))
	logs = runStaleDeputyCheck(t, owner)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"shared deputy state must suppress duplicate owner email, sent %d total",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.alarm_held") {
		t.Fatalf("the owner must log alarm suppression:\n%s", logs)
	}
}
