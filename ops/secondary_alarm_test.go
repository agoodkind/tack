package ops

import (
	"context"
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
)

// TestBackupStalenessDeputyDefersWhileThePrimaryRuns checks repeated deferral
// without email or fault recording while recent primary evidence exists.
func TestBackupStalenessDeputyDefersWhileThePrimaryRuns(t *testing.T) {
	now := time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	installSystemLedger(
		t,
		operatorRunRow(primaryService, audit.VerbOpsBackupStalenessCheck, now.Add(-7*time.Minute)),
	)
	cfg := deputyBackupStalenessConfig(t, primaryService)

	for run := 1; run <= 2; run++ {
		logs := runStaleDeputyCheck(t, cfg)
		if len(captured.messages) != 0 {
			t.Fatalf(
				"run %d: recent primary evidence must suppress deputy email, sent %d",
				run,
				len(captured.messages),
			)
		}

		if _, found := alarmedBackupMetrics(t, cfg); found {
			t.Fatalf("run %d: deferral must not record a fault", run)
		}

		if !strings.Contains(logs, "msg=backup.staleness.alarm_deferred") ||
			!strings.Contains(logs, backupStalenessRehearsalName) ||
			!strings.Contains(logs, "primary="+primaryService) ||
			!strings.Contains(logs, "primary_seen_at=2026-09-05T03:53:00") {
			t.Fatalf(
				"run %d: deferral logs must include metrics, primary identity, and its run time:\n%s",
				run,
				logs,
			)
		}
	}
}

// TestBackupStalenessDeputyMailsWhenThePrimaryHasNotRun excludes deputy checks
// and unrelated primary operations from proof of recent primary checking.
func TestBackupStalenessDeputyMailsWhenThePrimaryHasNotRun(t *testing.T) {
	now := time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	installSystemLedger(
		t,
		operatorRunRow(deputyService, audit.VerbOpsBackupStalenessCheck, now.Add(-time.Minute)),
		operatorRunRow(primaryService, audit.VerbOpsBackupRestoreDrill, now.Add(-time.Minute)),
	)
	cfg := deputyBackupStalenessConfig(t, primaryService)

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"the deputy must email once without a recent primary check, sent %d",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_not_seen") ||
		!strings.Contains(logs, "primary="+primaryService) ||
		!strings.Contains(logs, "window=25m0s") {
		t.Fatalf("missing-primary logs must include service and window:\n%s", logs)
	}

	if alarmed, found := alarmedBackupMetrics(t, cfg); !found || len(alarmed) != 1 {
		t.Fatalf("state must record accepted email, found = %v state = %v", found, alarmed)
	}

	runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"recorded faults must suppress duplicate email, sent %d total",
			len(captured.messages),
		)
	}
}

// TestBackupStalenessDeputyMailsWhenThePrimaryRanTooLongAgo checks expiry of
// primary evidence outside the configured activity window.
func TestBackupStalenessDeputyMailsWhenThePrimaryRanTooLongAgo(t *testing.T) {
	now := time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	installSystemLedger(
		t,
		operatorRunRow(primaryService, audit.VerbOpsBackupStalenessCheck, now.Add(-26*time.Minute)),
	)
	cfg := deputyBackupStalenessConfig(t, primaryService)

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"expired primary evidence must permit deputy email, sent %d",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_not_seen") {
		t.Fatalf("logs must report missing recent primary activity:\n%s", logs)
	}
}

// TestBackupStalenessDeputyMailsWhenTheLedgerCannotBeRead checks production
// reader failure against a refused connection and subsequent fault email.
func TestBackupStalenessDeputyMailsWhenTheLedgerCannotBeRead(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	cfg := deputyBackupStalenessConfig(t, primaryService)
	cfg.AuditReaderDSN = "tack_audit_reader@tcp(127.0.0.1:1)/tack?timeout=1s"

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"an unreadable ledger must permit one deputy email, sent %d",
			len(captured.messages),
		)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_not_seen") ||
		!strings.Contains(logs, "err=") ||
		!strings.Contains(logs, "connection refused") {
		t.Fatalf("logs must report unreadable ledger details:\n%s", logs)
	}

	if alarmed, found := alarmedBackupMetrics(t, cfg); !found || len(alarmed) != 1 {
		t.Fatalf("state must record accepted email, found = %v state = %v", found, alarmed)
	}
}

// TestBackupStalenessDeputyEmailsAfterLedgerTimeout checks a bounded unanswered
// query followed by deputy email and an observation-failure log.
func TestBackupStalenessDeputyEmailsAfterLedgerTimeout(t *testing.T) {
	fixBackupStalenessClock(t, time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC))
	captured := captureBackupAlarmSends(t, nil)
	previousTimeout := backupAlarmPrimaryQueryTimeout
	backupAlarmPrimaryQueryTimeout = 50 * time.Millisecond
	t.Cleanup(func() { backupAlarmPrimaryQueryTimeout = previousTimeout })
	ledger := &blockingLedger{blockedFor: 0}
	previousOpen := backupAlarmLedgerOpenFunc
	backupAlarmLedgerOpenFunc = func(context.Context, *config.Config) (backupAlarmLedger, error) {
		return backupAlarmLedger{source: ledger, close: ledger.Close}, nil
	}
	t.Cleanup(func() { backupAlarmLedgerOpenFunc = previousOpen })
	cfg := deputyBackupStalenessConfig(t, primaryService)

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"a timed-out ledger read must permit one deputy email, sent %d",
			len(captured.messages),
		)
	}

	if ledger.blockedFor == 0 || ledger.blockedFor > time.Second {
		t.Fatalf("query timeout must bound the read, observed duration %s", ledger.blockedFor)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_not_seen") ||
		!strings.Contains(logs, "context deadline exceeded") {
		t.Fatalf("logs must classify the timed-out read as unreadable:\n%s", logs)
	}
}
