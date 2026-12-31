package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestBackupStalenessAlarmMailsAgainAfterAClear checks fault-state removal
// after recovery and a new email after a later failure.
func TestBackupStalenessAlarmMailsAgainAfterAClear(t *testing.T) {
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	store := newBackupTestStore(t, nil)
	cfg := storedBackupStalenessConfig(t, store)
	rehearsalKey := backupStatusKey(backupStalenessRehearsalName)
	freshRehearsal := marshalBackupStatusMarker(
		t,
		now.Add(-6*time.Hour),
		"restore drill passed every leg",
	)

	// The first run observes an absent rehearsal marker.
	runStaleBackupStalenessCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf("the first fault must email once, sent %d", len(captured.messages))
	}

	wantSubject := "[" + backupAlarmHost() + "] Backup check reported a problem"
	if captured.messages[0].Subject != wantSubject {
		t.Errorf("subject = %q, want %q", captured.messages[0].Subject, wantSubject)
	}

	// A fresh marker clears the fault without another email.
	store.put(rehearsalKey, freshRehearsal)
	var out bytes.Buffer
	if err := RunBackupStalenessCheck(context.Background(), cfg, &out); err != nil {
		t.Fatalf("the check must pass with every mechanism fresh: %v\n%s", err, out.String())
	}

	if len(captured.messages) != 1 {
		t.Fatalf("recovery must not send email, sent %d total", len(captured.messages))
	}

	alarmed, _ := alarmedBackupMetrics(t, cfg)
	if _, ok := alarmed[backupStalenessRehearsalName]; ok {
		t.Fatalf("recovery must remove the recorded fault, state = %v", alarmed)
	}

	// Removing the marker creates a distinct second fault.
	store.remove(rehearsalKey)
	runStaleBackupStalenessCheck(t, cfg)
	if len(captured.messages) != 2 {
		t.Fatalf("a second fault must email again, sent %d total", len(captured.messages))
	}
}

// TestBackupStalenessAlarmRetriesAnUnsentMail checks unchanged stale verdicts,
// absence of accepted state after delivery failure, and retry until acceptance.
func TestBackupStalenessAlarmRetriesAnUnsentMail(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC))
	sendErr := errors.New("smtp dial mail.example.test:587: connection refused")
	captured := captureBackupAlarmSends(t, sendErr)
	cfg := unreachableBackupStalenessConfig(t, "backups@example.test")

	var out bytes.Buffer
	err := RunBackupStalenessCheck(context.Background(), cfg, &out)
	if err == nil {
		t.Fatal("failed alarm delivery must not make a stale run succeed")
	}

	if errors.Is(err, sendErr) || strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("delivery failure must not replace the returned stale verdict: %v", err)
	}

	if !strings.Contains(err.Error(), "past threshold") {
		t.Fatalf("the returned error must remain the staleness verdict: %v", err)
	}

	if len(captured.messages) != 1 {
		t.Fatalf("delivery attempts = %d, want 1", len(captured.messages))
	}

	if alarmed, found := alarmedBackupMetrics(t, cfg); found && len(alarmed) != 0 {
		t.Fatalf("refused delivery must not record acceptance, state = %v", alarmed)
	}

	captured.sendErr = nil
	runStaleBackupStalenessCheck(t, cfg)
	if len(captured.messages) != 2 {
		t.Fatalf("the next run must retry delivery, attempts = %d", len(captured.messages))
	}

	if alarmed, found := alarmedBackupMetrics(t, cfg); !found || len(alarmed) != 1 {
		t.Fatalf("state must record acceptance, found = %v state = %v", found, alarmed)
	}

	runStaleBackupStalenessCheck(t, cfg)
	if len(captured.messages) != 2 {
		t.Fatalf(
			"recorded acceptance must suppress duplicate email, attempts = %d",
			len(captured.messages),
		)
	}
}

// TestBackupStalenessAlarmSkipsDeliveryWithoutRecipient checks reporting and
// stale failure without SMTP attempts or accepted-fault state.
func TestBackupStalenessAlarmSkipsDeliveryWithoutRecipient(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	cfg := unreachableBackupStalenessConfig(t, "")

	report := runStaleBackupStalenessCheck(t, cfg)
	if len(captured.messages) != 0 {
		t.Fatalf(
			"an absent recipient must prevent delivery attempts, got %d",
			len(captured.messages),
		)
	}

	if report == "" {
		t.Fatal("the command must still print a report without a recipient")
	}

	if _, found := alarmedBackupMetrics(t, cfg); found {
		t.Fatal("skipped delivery must not create accepted-fault state")
	}
}

// TestBackupStalenessCheckSkipsEmailForFreshMetrics checks fresh report output
// without an alarm email against a fresh rehearsal marker fixture.
func TestBackupStalenessCheckSkipsEmailForFreshMetrics(t *testing.T) {
	now := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)

	objects := map[string][]byte{
		backupStatusKey(backupStalenessRehearsalName): marshalBackupStatusMarker(
			t,
			now.Add(-6*time.Hour),
			"restore drill passed every leg",
		),
	}
	cfg := storedBackupStalenessConfig(t, newBackupTestStore(t, objects))

	var out bytes.Buffer
	if err := RunBackupStalenessCheck(context.Background(), cfg, &out); err != nil {
		t.Fatalf(
			"the check must pass with every mechanism inside its threshold: %v\n%s",
			err,
			out.String(),
		)
	}

	if strings.Contains(out.String(), "STALE") {
		t.Fatalf("fresh metrics must not report STALE:\n%s", out.String())
	}

	if len(captured.messages) != 0 {
		t.Fatalf("a healthy run must not send email, sent %d", len(captured.messages))
	}
}

func marshalBackupStatusMarker(t *testing.T, at time.Time, detail string) []byte {
	t.Helper()
	body, err := json.Marshal(backupStatusMarker{
		At:     at,
		Detail: detail,
	})
	if err != nil {
		t.Fatalf("marshal marker: %v", err)
	}

	return body
}
