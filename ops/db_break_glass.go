package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/runtime/clispec"
)

var (
	errBreakGlassAlarmEmailRequired = errors.New(
		"TACK_BACKUP_ALARM_EMAIL is empty; the command must email the statement before execution",
	)
	errBreakGlassReasonRequired = errors.New(
		"a reason is required for the ledger record and the alarm email",
	)
)

const (
	// dbBreakGlassCaller identifies the command in the alarm email.
	dbBreakGlassCaller = "tack-ops ops db sql"
	// dbBreakGlassTimeLayout prints the time zone beside the clock value.
	dbBreakGlassTimeLayout = "3:04 PM MST on Jan 2, 2006"
	// dbBreakGlassRecordTimeout limits each ledger write independently of
	// command cancellation, as the token commands do.
	dbBreakGlassRecordTimeout = 30 * time.Second
	// dbBreakGlassRowLimit caps rows returned by a statement. Export commands
	// support streaming larger result sets.
	dbBreakGlassRowLimit = 1000
)

// dbSQLDeps provides the command's config, audit writer, and operator identity.
type dbSQLDeps struct {
	cfg      *config.Config
	outbox   audit.OutboxWriter
	identity audit.OperatorIdentitySource
}

// dbSQLResult reports the statement's outcome. Positional cells preserve
// duplicate column names. SQL null values use JSON null rather than strings.
type dbSQLResult struct {
	clispec.ResultMarker

	Command      string      `json:"command"`
	DryRun       bool        `json:"dry_run"`
	Statement    string      `json:"statement"`
	Reason       string      `json:"reason"`
	MailedTo     string      `json:"mailed_to,omitempty"`
	CommandTag   string      `json:"command_tag,omitempty"`
	RowsReturned int         `json:"rows_returned"`
	Truncated    bool        `json:"truncated"`
	Columns      []string    `json:"columns,omitempty"`
	Rows         [][]*string `json:"rows,omitempty"`
}

func runDBSQL(
	ctx context.Context,
	deps dbSQLDeps,
	input dbSQLInput,
	sink clispec.ResultSink,
	execute bool,
) error {
	statement := strings.TrimSpace(input.Statement)
	reason := strings.TrimSpace(input.Reason)
	if statement == "" {
		return errAStatementIsRequired
	}

	if reason == "" {
		return errBreakGlassReasonRequired
	}

	if deps.cfg.BackupAlarmEmail == "" {
		return errBreakGlassAlarmEmailRequired
	}

	result := dbSQLResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.db.sql",
		DryRun:       !execute,
		Statement:    statement,
		Reason:       reason,
		MailedTo:     deps.cfg.BackupAlarmEmail,
		CommandTag:   "",
		RowsReturned: 0,
		Truncated:    false,
		Columns:      nil,
		Rows:         nil,
	}
	if !execute {
		return writeDBSQLResult(ctx, sink, result)
	}

	principal, err := deps.identity.Resolve(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "db.break_glass.principal_failed", slog.String("err", err.Error()))

		return fmt.Errorf("resolve the operator for the break-glass statement: %w", err)
	}

	if err := mailDBBreakGlass(ctx, deps.cfg, principal, statement, reason); err != nil {
		return err
	}

	startedAt := clock.Now().UTC()
	extra := dbBreakGlassExtra{
		AttemptID:  uuid.Must(uuid.NewV7()),
		Statement:  dbStatementOperation(statement),
		Reason:     reason,
		MailedTo:   deps.cfg.BackupAlarmEmail,
		SessionID:  principal.SessionID,
		OnBehalfOf: onBehalfOfWithReason(principal, reason),
	}
	if err := recordDBBreakGlass(
		ctx,
		deps.outbox,
		principal,
		extra,
		startedAt,
		audit.OutcomeAttempted,
		nil,
	); err != nil {
		return err
	}

	outcome, runErr := runDBStatement(ctx, deps.cfg.DatabaseURL, statement)
	if dbStatementDenied(runErr) {
		denial := &audit.EventError{
			Code:    "permission_denied",
			Message: "database refused this operation",
		}
		if err := recordDBBreakGlass(
			ctx,
			deps.outbox,
			principal,
			extra,
			startedAt,
			audit.OutcomeRefused,
			denial,
		); err != nil {
			return errors.Join(runErr, err)
		}
	}

	if runErr != nil {
		return runErr
	}

	result.CommandTag, result.Columns, result.Rows = outcome.Tag, outcome.Columns, outcome.Rows
	result.RowsReturned, result.Truncated = len(outcome.Rows), outcome.Truncated

	return writeDBSQLResult(ctx, sink, result)
}
