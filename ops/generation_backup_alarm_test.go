package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/core/config"
)

// readBackupAlarmStateFile reads local state, including its generation, or
// returns found=false when the file does not exist.
func readBackupAlarmStateFile(t *testing.T, cfg *config.Config) (state backupAlarmState, found bool) {
	t.Helper()
	body, err := os.ReadFile(backupAlarmStatePath(cfg))
	if errors.Is(err, os.ErrNotExist) {
		return state, false
	}
	if err != nil {
		t.Fatalf("read alarm state: %v", err)
	}
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode alarm state %q: %v", body, err)
	}
	return state, true
}

// readSharedBackupAlarmMemory reads shared state, including its generation,
// or returns found=false when the object does not exist.
func readSharedBackupAlarmMemory(t *testing.T, store *backupTestStore) (
	state backupAlarmState,
	found bool,
) {
	t.Helper()
	body, ok := store.object(backupAlarmMemoryKey)
	if !ok {
		return state, false
	}
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode shared alarm memory %q: %v", body, err)
	}
	return state, true
}

// TestBackupStalenessAlarmAdoptsAClearTheOtherCheckerRecorded checks that a
// newer shared generation replaces a stale local fault before another failure.
// Union alone would incorrectly suppress the second fault's email.
func TestBackupStalenessAlarmAdoptsAClearTheOtherCheckerRecorded(t *testing.T) {
	now := time.Date(2026, 9, 6, 1, 25, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	owner := storedBackupStalenessConfig(t, store)
	deputy := storedDeputyBackupStalenessConfig(t, store)
	rehearsalKey := backupStatusKey(backupStalenessRehearsalName)

	runStaleBackupStalenessCheck(t, owner)
	if len(captured.messages) != 1 {
		t.Fatalf("the first fault must email once, sent %d", len(captured.messages))
	}
	ownerFile, _ := readBackupAlarmStateFile(t, owner)
	if ownerFile.Generation != 1 || len(ownerFile.Alarmed) != 1 {
		t.Fatalf("local owner state must match shared generation 1, got %+v", ownerFile)
	}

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
	shared, _ := readSharedBackupAlarmMemory(t, store)
	if shared.Generation != 2 || len(shared.Alarmed) != 0 {
		t.Fatalf(
			"deputy recovery must produce shared generation 2 with an empty fault map, got %+v",
			shared,
		)
	}

	store.remove(rehearsalKey)
	logs := runStaleDeputyCheck(t, owner)
	if len(captured.messages) != 2 {
		t.Fatalf(
			"the owner must adopt shared recovery and email the second fault, sent %d total",
			len(captured.messages),
		)
	}
	if !strings.Contains(logs, "msg=backup.staleness.alarm_memory_adopted") ||
		!strings.Contains(logs, "generation=2 local_generation=1") {
		t.Fatalf("the owner must log adoption of newer shared state:\n%s", logs)
	}
	shared, _ = readSharedBackupAlarmMemory(t, store)
	ownerFile, _ = readBackupAlarmStateFile(t, owner)
	if shared.Generation != 3 || ownerFile.Generation != 3 || len(shared.Alarmed) != 1 {
		t.Fatalf(
			"the second email must update shared and local state to generation 3, shared %+v local %+v",
			shared,
			ownerFile,
		)
	}
}
