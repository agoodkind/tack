package ops

import (
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/core/audit"
)

// TestBackupStalenessDeputyDefersAfterPrimaryCommitsDuringGrace checks the
// second ledger read after a primary event appears during the grace interval.
func TestBackupStalenessDeputyDefersAfterPrimaryCommitsDuringGrace(t *testing.T) {
	now := time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	ledger := installSystemLedger(t)
	cfg := deputyBackupStalenessConfig(t, primaryService)
	// Fixed test time places the event one second before the second read.
	waits := skipBackupAlarmGrace(
		t,
		func() {
			ledger.rowsByOrg[audit.SystemOrgID()] = append(
				ledger.rowsByOrg[audit.SystemOrgID()],
				operatorRunRow(
					primaryService,
					audit.VerbOpsBackupStalenessCheck,
					now.Add(-time.Second),
				),
			)
		},
	)

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 0 {
		t.Fatalf(
			"a primary commit during grace must defer deputy email, sent %d",
			len(captured.messages),
		)
	}

	if _, found := alarmedBackupMetrics(t, cfg); found {
		t.Fatal("deferral must not record a fault")
	}

	if *waits != 1 {
		t.Fatalf("grace waits = %d, want 1", *waits)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_grace") ||
		!strings.Contains(logs, "seconds=90") ||
		!strings.Contains(logs, "msg=backup.staleness.alarm_deferred") {
		t.Fatalf("logs must report the grace wait and deferral:\n%s", logs)
	}
}

// TestBackupStalenessDeputyEmailsWhenPrimaryAbsentAfterGrace checks one grace
// wait and one email after both ledger reads fail to find recent primary work.
func TestBackupStalenessDeputyEmailsWhenPrimaryAbsentAfterGrace(t *testing.T) {
	now := time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	installSystemLedger(t)
	cfg := deputyBackupStalenessConfig(t, primaryService)
	waits := skipBackupAlarmGrace(t, func() {})

	logs := runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf(
			"the deputy must email once when primary work remains absent after grace, sent %d",
			len(captured.messages),
		)
	}

	if *waits != 1 {
		t.Fatalf("grace waits = %d, want 1", *waits)
	}

	if !strings.Contains(logs, "msg=backup.staleness.primary_grace") ||
		!strings.Contains(logs, "msg=backup.staleness.primary_not_seen") {
		t.Fatalf("logs must report grace and absent primary work:\n%s", logs)
	}
}

// TestBackupStalenessPrimaryEmailsWithoutLedgerRead checks that an unset
// primary service selects primary behavior independently of ledger evidence.
func TestBackupStalenessPrimaryEmailsWithoutLedgerRead(t *testing.T) {
	now := time.Date(2026, 9, 5, 4, 0, 0, 0, time.UTC)
	fixBackupStalenessClock(t, now)
	captured := captureBackupAlarmSends(t, nil)
	ledger := installSystemLedger(
		t,
		operatorRunRow(primaryService, audit.VerbOpsBackupStalenessCheck, now.Add(-time.Minute)),
	)
	cfg := deputyBackupStalenessConfig(t, "")

	runStaleDeputyCheck(t, cfg)
	if len(captured.messages) != 1 {
		t.Fatalf("the primary must email once, sent %d", len(captured.messages))
	}

	if ledger.served[audit.SystemOrgID()] != 0 {
		t.Fatalf(
			"the primary must not read ledger rows, read %d",
			ledger.served[audit.SystemOrgID()],
		)
	}
}
