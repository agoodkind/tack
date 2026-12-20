package integration_test

import (
	"bytes"
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/test/integration"
)

const (
	searchReadDeployCommit = "tack-617-read-regression"
	searchReadSession      = "tack-617-test-session"
)

func searchReadCommand(
	t *testing.T,
	cfg *config.Config,
	pool *sql.DB,
	operatorID uuid.UUID,
	command ...string,
) (*cobra.Command, *bytes.Buffer) {
	t.Helper()

	return searchReadCommandWithOutbox(t, cfg, audit.NewTiDBOutbox(pool), operatorID, command...)
}

func searchReadCommandWithOutbox(
	t *testing.T,
	cfg *config.Config,
	outbox audit.OutboxWriter,
	operatorID uuid.UUID,
	command ...string,
) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	cfgCopy := *cfg
	if cfgCopy.SQLBackend == "" {
		cfgCopy.SQLBackend = config.SQLBackendTiDB
	}

	factory := cli.System(&cfgCopy)
	output := &bytes.Buffer{}
	factory.Out, factory.Err = output, &bytes.Buffer{}
	configureSearchReadAuditOutbox(t, factory, outbox)
	root := integration.SearchCommandRoot(factory)
	root.SetArgs(
		append(
			[]string{
				"--execute",
				"--output",
				"json",
				"--operator-id",
				operatorID.String(),
				"--operator-email",
				searchSettingsOperatorEmail,
				"--operator-name",
				"Search Test",
				"--operator-service",
				searchReadService(operatorID),
				"--operator-session",
				searchReadSession,
				"--deploy-commit",
				searchReadDeployCommit,
			},
			command...,
		),
	)

	return root, output
}

func configureSearchReadAudit(t *testing.T, factory *cli.Factory, pool *sql.DB) {
	t.Helper()
	configureSearchReadAuditOutbox(t, factory, audit.NewTiDBOutbox(pool))
}

func configureSearchReadAuditOutbox(
	t *testing.T,
	factory *cli.Factory,
	outbox audit.OutboxWriter,
) {
	t.Helper()
	factory.SetAuditOutbox(outbox)
	probeQuery := readTestSQL(t, "search_read_infrastructure.sql")
	factory.SetAuditInfrastructureProbe(
		func(ctx context.Context) (audit.InfrastructureState, error) {
			connection, err := tidb.NewPool(ctx, factory.Cfg.DatabaseURL)
			if err != nil {
				return audit.InfrastructureState{}, err
			}

			defer func() { _ = connection.Close() }()
			var state audit.InfrastructureState
			err = connection.QueryRowContext(ctx, probeQuery).Scan(
				&state.OutboxTableExists,
				&state.OperatorLoginExists,
				&state.OperatorReadsExist,
			)

			return state, err
		},
	)
}

func searchReadService(
	operatorID uuid.UUID,
) string {
	return "tack-search-read-" + operatorID.String()
}
