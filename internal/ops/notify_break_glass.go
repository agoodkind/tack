package ops

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/send-email/mailer"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/clispec"
)

// mailDBBreakGlass emails the operator identity, statement, and reason to the
// alarm address before execution. Email failure prevents statement execution.
func mailDBBreakGlass(
	ctx context.Context,
	cfg *config.Config,
	principal audit.OperatorPrincipal,
	statement string,
	reason string,
) error {
	host := backupAlarmHost()
	identityLine, subjectEmail := dbBreakGlassMailIdentity(principal)
	message := mailer.Message{
		To:      cfg.BackupAlarmEmail,
		Subject: "Break-glass database statement on " + host + " by " + subjectEmail,
		Body: identityLine + "\n" +
			"Host: " + host + "\n" +
			"Time: " + clock.Now().UTC().Format(dbBreakGlassTimeLayout) + "\n" +
			"Reason: " + reason + "\n" +
			"Statement:\n" + statement + "\n",
		From:   "",
		Name:   "",
		Caller: dbBreakGlassCaller,
	}
	if err := backupAlarmSendFunc(ctx, cfg, message); err != nil {
		slog.ErrorContext(
			ctx,
			"db.break_glass.mail_undelivered",
			slog.String("to", cfg.BackupAlarmEmail),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf(
			"email delivery to %s failed; the break-glass statement did not run: %w",
			cfg.BackupAlarmEmail,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"db.break_glass.mail_sent",
		slog.String("to", cfg.BackupAlarmEmail),
	)

	return nil
}

// dbBreakGlassMailIdentity returns the first body line and subject email. A
// service principal with an accountable operator reports its agent, session,
// and operator email. Other principals report their own operator line and
// email.
func dbBreakGlassMailIdentity(principal audit.OperatorPrincipal) (string, string) {
	if principal.ActorType() == audit.ActorService && principal.OnBehalfOf != nil {
		accountable := principal.OnBehalfOf.OperatorEmail
		line := "Agent: " + principal.Name + " (session " + principal.SessionID + ") for " + accountable

		return line, accountable
	}

	line := "Operator: " + principal.Name + " <" + principal.Email + "> (" + principal.Source + ")"

	return line, principal.Email
}

func writeDBSQLResult(ctx context.Context, sink clispec.ResultSink, result dbSQLResult) error {
	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(ctx, "db.break_glass.report_failed", slog.String("err", err.Error()))

		return fmt.Errorf("write the break-glass report: %w", err)
	}

	return nil
}
