package ops

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

// TestBackupStalenessAlarmMailsWhenTheSharedMemoryCannotBeRead checks email
// delivery and local state persistence despite an unreadable shared object.
func TestBackupStalenessAlarmMailsWhenTheSharedMemoryCannotBeRead(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 9, 6, 1, 25, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(
		t,
		map[string][]byte{
			backupAlarmMemoryKey: bytes.Repeat([]byte("x"), smallObjectMaxBytes+1),
		},
	)
	cfg := storedBackupStalenessConfig(t, store)

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"unreadable shared state must not prevent fault email, sent %d",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "level=WARN msg=backup.staleness.alarm_memory_unreadable") ||
		!strings.Contains(logs, "key="+backupAlarmMemoryKey) ||
		!strings.Contains(logs, "larger than") {
		t.Fatalf("the warning must include the unreadable state key and error:\n%s", logs)
	}

	if alarmed, found := alarmedBackupMetrics(t, cfg); !found || len(alarmed) != 1 {
		t.Fatalf(
			"local state must record the accepted email, found = %v state = %v",
			found,
			alarmed,
		)
	}

	runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"local state must suppress duplicate email on the next run, sent %d total",
			len(captured.messages),
		)
	}
}

// TestBackupAlarmSharedStateAllowsEmailAfterRecovery checks shared recovery
// removal followed by another fault and duplicate suppression across guests.
func TestBackupAlarmSharedStateAllowsEmailAfterRecovery(t *testing.T) {
	now := time.Date(2026, 9, 6, 1, 25, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	owner := storedBackupStalenessConfig(t, store)
	deputy := storedDeputyBackupStalenessConfig(t, store)
	rehearsalKey := backupStatusKey(backupStalenessRehearsalName)

	// The owner observes the first rehearsal fault.
	runStaleBackupStalenessCheck(t, owner)
	if len(captured.messages) != 1 {
		t.Fatalf("the first fault must email once, sent %d", len(captured.messages))
	}

	if shared, _ := sharedAlarmedBackupMetrics(t, store); len(shared) != 1 ||
		shared[backupStalenessRehearsalName].IsZero() {
		t.Fatalf("shared state must record the rehearsal fault, state = %v", shared)
	}

	// The deputy observes successful rehearsal and removes the shared fault.
	store.put(
		rehearsalKey,
		marshalBackupStatusMarker(t, now.Add(-6*time.Hour), "restore drill passed every leg"),
	)
	var out bytes.Buffer
	if err := RunBackupStalenessCheck(context.Background(), deputy, &out); err != nil {
		t.Fatalf(
			"the deputy's check must pass with every mechanism fresh: %v\n%s",
			err,
			out.String(),
		)
	}

	if len(captured.messages) != 1 {
		t.Fatalf("recovery must not send email, sent %d total", len(captured.messages))
	}

	shared, found := sharedAlarmedBackupMetrics(t, store)
	if !found || len(shared) != 0 {
		t.Fatalf(
			"deputy recovery must remove the shared fault, found = %v state = %v",
			found,
			shared,
		)
	}

	// Removing the marker creates a second fault for the deputy.
	store.remove(rehearsalKey)
	runStaleDeputyCheck(t, deputy)
	if len(captured.messages) != 2 {
		t.Fatalf(
			"a second fault after recovery must email again, sent %d total",
			len(captured.messages),
		)
	}

	// Shared state suppresses the owner's duplicate second-fault email.
	runStaleBackupStalenessCheck(t, owner)
	if len(captured.messages) != 2 {
		t.Fatalf(
			"the owner must not duplicate the deputy's second email, sent %d total",
			len(captured.messages),
		)
	}
}
