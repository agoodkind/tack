package ops

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/cli"
)

// Service labels match the --operator-service identities recorded by checkers.
const (
	primaryService = "tack-backup"
	deputyService  = "tack-backup-deputy"
)

// deputyBackupStalenessConfig configures refused store and master connections
// with primary deferral. Tests replace grace delays with immediate callbacks.
func deputyBackupStalenessConfig(t *testing.T, primary string) *config.Config {
	t.Helper()
	cfg := unreachableBackupStalenessConfig(t, "backups@example.test")
	cfg.BackupAlarmPrimaryService = primary
	cfg.BackupAlarmPrimaryWindowSeconds = 1500
	cfg.BackupAlarmPrimaryGraceSeconds = 90
	skipBackupAlarmGrace(t, func() {})

	return cfg
}

// skipBackupAlarmGrace invokes during instead of waiting and counts requests.
func skipBackupAlarmGrace(t *testing.T, during func()) *int {
	t.Helper()
	waits := 0
	previous := backupAlarmSleepFunc
	backupAlarmSleepFunc = func(context.Context, time.Duration) {
		waits++
		during()
	}
	t.Cleanup(func() { backupAlarmSleepFunc = previous })

	return &waits
}

// blockingLedger simulates a ledger read that ends only after cancellation.
type blockingLedger struct{ blockedFor time.Duration }

func (l *blockingLedger) StreamQuery(
	ctx context.Context,
	_ audit.QueryFilter,
	_ audit.RowVisitor,
) error {
	started := time.Now()
	<-ctx.Done()
	l.blockedFor = time.Since(started)

	return fmt.Errorf("blocked ledger: %w", ctx.Err())
}

func (*blockingLedger) Close() {}

// systemLedger supplies operator rows while exercising the deputy's production
// query with a substituted ledger reader.
type systemLedger struct {
	rowsByOrg map[uuid.UUID][]audit.Row
	served    map[uuid.UUID]int
}

func (l *systemLedger) StreamQuery(
	_ context.Context,
	filter audit.QueryFilter,
	visit audit.RowVisitor,
) error {
	l.served[filter.OrgID]++

	for _, row := range l.rowsByOrg[filter.OrgID] {
		if filter.ActorID != uuid.Nil && row.ActorID != filter.ActorID {
			continue
		}

		if filter.Action != "" && row.Action != filter.Action {
			continue
		}

		if !filter.Oldest.IsZero() && row.EventTime.Before(filter.Oldest) {
			continue
		}

		if !filter.Latest.IsZero() && row.EventTime.After(filter.Latest) {
			continue
		}

		if err := visit(row); err != nil {
			return err
		}
	}

	return nil
}

func (*systemLedger) Close() {}

// installSystemLedger supplies the system-org fixture for ledger opening and
// returns its read counters for assertions.
func installSystemLedger(t *testing.T, rows ...audit.Row) *systemLedger {
	t.Helper()
	ledger := &systemLedger{
		rowsByOrg: map[uuid.UUID][]audit.Row{audit.SystemOrgID(): rows},
		served:    map[uuid.UUID]int{},
	}
	previous := backupAlarmLedgerOpenFunc
	backupAlarmLedgerOpenFunc = func(context.Context, *config.Config) (backupAlarmLedger, error) {
		return backupAlarmLedger{source: ledger, close: ledger.Close}, nil
	}
	t.Cleanup(func() { backupAlarmLedgerOpenFunc = previous })

	return ledger
}

// operatorRunRow reproduces the system organization, service actor, and
// operation verb from operator audit recording.
func operatorRunRow(service string, action audit.Verb, at time.Time) audit.Row {
	return audit.Row{
		OrgID:          audit.SystemOrgID(),
		EventTime:      at,
		EventID:        uuid.Must(uuid.NewV7()),
		Seq:            1,
		Shard:          0,
		ActorID:        cli.ServiceActorID(service),
		ActorKind:      1,
		Action:         string(action),
		Outcome:        audit.OutcomeOK,
		EntityKind:     "system",
		EntityID:       audit.SystemOrgID(),
		Context:        audit.EventContext{OrgID: audit.SystemOrgID(), Source: audit.SourceSystem},
		Delta:          nil,
		Error:          nil,
		Extra:          nil,
		PIIRef:         nil,
		PrevHash:       nil,
		RowHash:        nil,
		HashVersion:    3,
		IdempotencyKey: "",
	}
}

// runStaleDeputyCheck verifies the public command's stale verdict and returns
// contextual logger output.
func runStaleDeputyCheck(t *testing.T, cfg *config.Config) string {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(
		slog.NewTextHandler(
			&logs,
			&slog.HandlerOptions{
				AddSource:   false,
				Level:       slog.LevelDebug,
				ReplaceAttr: nil,
			},
		),
	)
	ctx := telemetry.WithLogger(context.Background(), logger)
	var out bytes.Buffer
	err := RunBackupStalenessCheck(ctx, cfg, &out)
	if err == nil {
		t.Fatal("a stale run must exit nonzero")
	}

	if !strings.Contains(err.Error(), "past threshold") {
		t.Fatalf("the returned error must be the staleness verdict: %v", err)
	}

	return logs.String()
}
