package ops

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/cli"
)

// backupAlarmPrimaryRunInWindow reads recent activity with one deadline for
// pool opening and query execution. The selection window ends at current time.
func backupAlarmPrimaryRunInWindow(
	ctx context.Context,
	cfg *config.Config,
	primary string,
	window time.Duration,
) (seenAt time.Time, seen bool, err error) {
	queryCtx, cancel := context.WithTimeout(ctx, backupAlarmPrimaryQueryTimeout)
	defer cancel()
	latest := opsNow().UTC()

	return newestBackupAlarmPrimaryRun(queryCtx, cfg, primary, latest.Add(-window), latest)
}

// newestBackupAlarmPrimaryRun selects staleness-check events for the primary's
// service actor in [oldest, latest). System-org and actor filters exclude
// unrelated commands and the deputy's own events.
// Missing events return seen=false.
func newestBackupAlarmPrimaryRun(
	ctx context.Context,
	cfg *config.Config,
	primary string,
	oldest time.Time,
	latest time.Time,
) (time.Time, bool, error) {
	ledger, err := backupAlarmLedgerOpenFunc(ctx, cfg)
	if err != nil {
		return time.Time{}, false, err
	}
	defer ledger.close()
	filter := audit.QueryFilter{
		OrgID:     audit.SystemOrgID(),
		Oldest:    oldest,
		Latest:    latest,
		Action:    string(audit.VerbOpsBackupStalenessCheck),
		ActorID:   cli.ServiceActorID(primary),
		EntityID:  uuid.Nil,
		RequestID: "",
		TraceID:   "",
		Limit:     1,

		BeforeTime: time.Time{},
		BeforeSeq:  0,
		NilOrg:     false,
	}
	var seenAt time.Time
	var seen bool
	err = ledger.source.StreamQuery(
		ctx,
		filter,
		func(row audit.Row) error {
			if !seen || row.EventTime.After(seenAt) {
				seenAt = row.EventTime
				seen = true
			}

			return nil
		},
	)
	if err != nil {
		wrapped := fmt.Errorf("read the primary's runs from the ledger: %w", err)
		telemetry.L(ctx).WarnContext(
			ctx,
			"backup.staleness.ledger_read_failed",
			slog.String("err", wrapped.Error()),
		)

		return time.Time{}, false, wrapped
	}

	return seenAt, seen, nil
}
