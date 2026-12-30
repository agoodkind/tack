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
	"goodkind.io/tack/internal/cli"
)

// ops qa datagen reports existing events for these verbs because it cannot
// run the host ledger commands or service jobs that record them.
var datagenLedgerVerbs = []string{
	string(audit.VerbOpsBackupRetention),
	string(audit.VerbOpsLedgerNodePrepare),
	string(audit.VerbOpsLedgerNodeWait),
	string(audit.VerbOpsLedgerBootstrapWait),
	string(audit.VerbOpsLedgerAuditBootstrap),
}

// datagenLedgerVerb is the row count and newest event time of one verb in one
// organization.
type datagenLedgerVerb struct {
	Verb          string `json:"verb"`
	Rows          int64  `json:"rows"`
	LatestEventAt string `json:"latest_event_time,omitempty"`
}

// datagenLedgerVerbsReport lists the row count of every requested verb in
// one organization, including zero counts.
type datagenLedgerVerbsReport struct {
	Command string              `json:"command"`
	ReadAt  string              `json:"read_at"`
	Verbs   []datagenLedgerVerb `json:"verbs"`
}

// datagenSearchAccessVerbs lists the audit verbs of the access rollout
// and rollback commands. The ops qa datagen command cannot run those
// operator commands. The seed reports the rows those commands wrote.
var datagenSearchAccessVerbs = []string{
	string(audit.VerbOpsSearchAccessRollout),
	string(audit.VerbOpsSearchAccessRollback),
}

// datagenSearchSettingsVerbs lists the audit verb of the ops search
// settings command. The ops qa datagen command does not hold the
// OpenSearch maintenance credentials that command reads. The seed reports
// the rows that command wrote.
var datagenSearchSettingsVerbs = []string{
	string(audit.VerbOpsSearchSettings),
}

// readDatagenLedgerVerbs reads the presence of each host-only ledger verb
// through AUDIT_READER_DSN. It does not record events of its own.
func readDatagenLedgerVerbs(ctx context.Context, factory *cli.Factory) (
	datagenLedgerVerbsReport,
	error,
) {
	return readDatagenVerbPresence(
		ctx,
		factory,
		audit.SystemOrgID(),
		"ops.qa.datagen.ledger_verbs",
		datagenLedgerVerbs,
	)
}

// readDatagenSearchAccessVerbs reads the presence of each access rollout
// and rollback verb through AUDIT_READER_DSN. It does not record events
// of its own.
func readDatagenSearchAccessVerbs(ctx context.Context, factory *cli.Factory) (
	datagenLedgerVerbsReport,
	error,
) {
	return readDatagenVerbPresence(
		ctx,
		factory,
		audit.SystemOrgID(),
		"ops.qa.datagen.search_access_verbs",
		datagenSearchAccessVerbs,
	)
}

// readDatagenSearchSettingsVerbs reads the presence of the ops search
// settings verb through AUDIT_READER_DSN. It does not record events of its
// own.
func readDatagenSearchSettingsVerbs(ctx context.Context, factory *cli.Factory) (
	datagenLedgerVerbsReport,
	error,
) {
	return readDatagenVerbPresence(
		ctx,
		factory,
		audit.SystemOrgID(),
		"ops.qa.datagen.search_settings_verbs",
		datagenSearchSettingsVerbs,
	)
}

// readDatagenVerbPresence reads the row count and newest event time of
// each verb in verbs in orgID. It uses command as the report label.
func readDatagenVerbPresence(
	ctx context.Context,
	factory *cli.Factory,
	orgID uuid.UUID,
	command string,
	verbs []string,
) (datagenLedgerVerbsReport, error) {
	report := datagenLedgerVerbsReport{
		Command: command,
		ReadAt:  clock.Now().UTC().Format(time.RFC3339Nano),
		Verbs:   nil,
	}
	if err := requireDatagenLedgerReader(ctx, factory); err != nil {
		return report, err
	}

	reader, err := factory.OpenAuditReader(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"qa.datagen.ledger_verbs_reader_failed",
			slog.String("err", err.Error()),
		)

		return report, fmt.Errorf("open the ledger reader from AUDIT_READER_DSN: %w", err)
	}
	defer reader.Close()
	presence, err := reader.VerbPresence(ctx, orgID, verbs)
	if err != nil {
		wrapped := fmt.Errorf("read the ledger verb presence: %w", err)
		slog.ErrorContext(
			ctx,
			"qa.datagen.ledger_verbs_failed",
			slog.String("err", wrapped.Error()),
		)

		return report, wrapped
	}

	for _, verb := range presence {
		entry := datagenLedgerVerb{Verb: verb.Verb, Rows: verb.Rows, LatestEventAt: ""}
		if verb.Latest != nil {
			entry.LatestEventAt = verb.Latest.UTC().Format(time.RFC3339Nano)
		}

		report.Verbs = append(report.Verbs, entry)
	}

	return report, nil
}

var errDatagenLedgerReader = errors.New("the ledger verb report needs AUDIT_READER_DSN")

func requireDatagenLedgerReader(ctx context.Context, factory *cli.Factory) error {
	if strings.TrimSpace(factory.Cfg.AuditReaderDSN) != "" {
		return nil
	}

	slog.ErrorContext(
		ctx,
		"qa.datagen.ledger_verbs_config_missing",
		slog.String("err", errDatagenLedgerReader.Error()),
	)

	return errDatagenLedgerReader
}
