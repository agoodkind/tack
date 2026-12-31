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

	"goodkind.io/send-email/mailer"

	"goodkind.io/tack/core/config"
)

// capturedBackupAlarm records messages from the production command with only
// SMTP delivery substituted. Store access and message composition remain real.
type capturedBackupAlarm struct {
	messages []mailer.Message
	sendErr  error
}

// captureBackupAlarmSends records delivery attempts and restores the sender
// after the test.
func captureBackupAlarmSends(t *testing.T, sendErr error) *capturedBackupAlarm {
	t.Helper()
	captured := &capturedBackupAlarm{sendErr: sendErr}
	previous := backupAlarmSendFunc
	backupAlarmSendFunc = func(_ context.Context, _ *config.Config, message mailer.Message) error {
		captured.messages = append(captured.messages, message)

		return captured.sendErr
	}
	t.Cleanup(func() { backupAlarmSendFunc = previous })

	return captured
}

// fixBackupStalenessClock fixes all metric comparison times for a test.
func fixBackupStalenessClock(t *testing.T, now time.Time) {
	t.Helper()
	nowFunc = func() time.Time { return now }
	t.Cleanup(func() { nowFunc = time.Now })
}

// unreachableBackupStalenessConfig supplies refused store connections
// with a fresh local state directory. Undatable metrics count as stale.
func unreachableBackupStalenessConfig(t *testing.T, recipient string) *config.Config {
	t.Helper()
	backupS3Attempts(t, 1)

	return &config.Config{
		BackupRoot:                         t.TempDir(),
		BackupS3Endpoint:                   "http://127.0.0.1:1",
		BackupS3AccessKey:                  "test-access", // gitleaks:allow test placeholder
		BackupS3SecretKey:                  "test-secret", // gitleaks:allow test placeholder
		BackupS3Region:                     "us-east-1",
		BackupS3BucketMain:                 "tack-backups",
		BackupFDBContinuous:                false,
		BackupStalenessRehearsalMaxSeconds: 691200,
		BackupStalenessFDBMaxSeconds:       7200,
		BackupAlarmEmail:                   recipient,
	}
}

// storedBackupStalenessConfig uses the fixture bucket, explicit thresholds,
// and a test email recipient.
func storedBackupStalenessConfig(t *testing.T, store *backupTestStore) *config.Config {
	t.Helper()
	cfg := store.config()
	cfg.BackupRoot = t.TempDir()
	cfg.BackupFDBContinuous = false
	cfg.BackupStalenessRehearsalMaxSeconds = 691200
	cfg.BackupStalenessFDBMaxSeconds = 7200
	cfg.BackupAlarmEmail = "backups@example.test"

	return cfg
}

// runStaleBackupStalenessCheck verifies the command's stale error independently
// of email delivery and returns its report.
func runStaleBackupStalenessCheck(t *testing.T, cfg *config.Config) string {
	t.Helper()
	var out bytes.Buffer
	err := RunBackupStalenessCheck(context.Background(), cfg, &out)
	if err == nil {
		t.Fatal("a stale run must exit nonzero")
	}

	if !strings.Contains(err.Error(), "past threshold") {
		t.Fatalf("the returned error must be the staleness verdict: %v", err)
	}

	return out.String()
}

// alarmedBackupMetrics reads locally recorded faults or returns found=false
// when the state file does not exist.
func alarmedBackupMetrics(
	t *testing.T,
	cfg *config.Config,
) (alarmed map[string]time.Time, found bool) {
	t.Helper()
	body, err := os.ReadFile(backupAlarmStatePath(cfg))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false
	}

	if err != nil {
		t.Fatalf("read alarm state: %v", err)
	}

	var state backupAlarmState
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatalf("decode alarm state %q: %v", body, err)
	}

	return state.Alarmed, true
}

// TestBackupStalenessAlarmMailsOncePerFault checks one email across repeated
// stale runs, persisted acceptance state, and configured message identity.
func TestBackupStalenessAlarmMailsOncePerFault(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	cfg := unreachableBackupStalenessConfig(t, "backups@example.test")
	if _, found := alarmedBackupMetrics(t, cfg); found {
		t.Fatal("a fresh backup root must not contain alarm state")
	}

	for run := 1; run <= 3; run++ {
		runStaleBackupStalenessCheck(t, cfg)
		if len(captured.messages) != 1 {
			t.Fatalf(
				"after run %d the fault must produce exactly one email, sent %d",
				run,
				len(captured.messages),
			)
		}
	}

	alarmed, found := alarmedBackupMetrics(t, cfg)
	if !found {
		t.Fatal("state must record accepted email")
	}

	if _, ok := alarmed[backupStalenessRehearsalName]; !ok {
		t.Errorf("state does not record fault %s: %v", backupStalenessRehearsalName, alarmed)
	}

	if len(alarmed) != 1 {
		t.Errorf("recorded faults = %d, want 1 observed metric: %v", len(alarmed), alarmed)
	}

	message := captured.messages[0]
	if message.To != "backups@example.test" {
		t.Errorf("To = %q, want the configured recipient", message.To)
	}

	if message.From != "" {
		t.Errorf("From = %q, want empty for the library's -mailer@ sender", message.From)
	}

	if message.Caller == "" {
		t.Error("Caller must identify the command that raised the alarm")
	}
}
