package integration_test

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"goodkind.io/tack/adapters/tidb"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/internal/cli"
)

const (
	// readerErrorSecret is the password text in the malformed DSN.
	readerErrorSecret = "parts@secret"
	// readerMalformedDSN is a TiDB connection string that mysql.ParseDSN cannot parse.
	readerMalformedDSN = "nobody:manifest@" + readerErrorSecret + "@tcp([::1]:1/tack"
	// readerParseFailure is the text tidb.NewPool returns when a DSN does not parse.
	readerParseFailure = "parse TiDB connection string"
	// readerFixedMessage is the text checked in logs and errors for a malformed TiDB DSN.
	readerFixedMessage = "parse TiDB connection string"
	// readerParseErrorText is the raw password fragment that must not appear in output.
	readerParseErrorText = "manifest@" + readerErrorSecret
	// readerConnectFailure is the text tidb.NewPool returns when connecting or pinging fails.
	readerConnectFailure = "ping TiDB"
	// readerConnectSecret is the password in the parseable connection strings.
	readerConnectSecret = "reader-connect-secret"
	// readerRefusedPortDSN is a valid MySQL DSN with a port that refuses connections.
	readerRefusedPortDSN = "nobody:" + readerConnectSecret + "@tcp([::1]:1)/tack?timeout=1s"
	// readerSlashPasswordDSN is a valid MySQL DSN with a slash in the password.
	readerSlashPasswordDSN = "nobody:1/" + readerConnectSecret + "@tcp([::1]:1)/tack?timeout=1s"
	// readerErrorOperatorKey is the operator email used for the test runs.
	readerErrorOperatorKey = "reader-errors@example.test"
)

type readerErrorCommand struct {
	args       []string
	rows       int
	storesFail bool
}

type readerErrorDSN struct {
	name      string
	dsn       string
	required  string
	forbidden []string
}

var readerMalformedCase = readerErrorDSN{
	name:      "malformed",
	dsn:       readerMalformedDSN,
	required:  readerFixedMessage,
	forbidden: []string{readerErrorSecret, readerParseErrorText},
}

// TestAuditExportReaderErrorOmitsConnectionString checks that tidb.NewPool
// returns readerParseFailure for a malformed DSN without leaking the password.
// It then runs audit export through the built server with the malformed
// AUDIT_READER_DSN and checks standard output, standard error, the text log,
// and stored audit rows for forbidden text. It also requires the log to
// contain readerFixedMessage.
func TestAuditExportReaderErrorOmitsConnectionString(t *testing.T) {
	if _, err := tidb.NewPool(t.Context(), readerMalformedDSN); err == nil ||
		!strings.Contains(err.Error(), readerParseFailure) ||
		strings.Contains(err.Error(), readerErrorSecret) {
		t.Fatalf(
			"tidb.NewPool with the malformed DSN returned %v, want %q without secret",
			err,
			readerParseFailure,
		)
	}

	ledger := startNodeAuditLedger(t)
	operatorID, now := uuid.Must(uuid.NewV7()), clock.Now().UTC()
	run := builtAuditCommand(
		t,
		readerMalformedDSN,
		"--execute",
		"--operator-id",
		operatorID.String(),
		"--operator-email",
		readerErrorOperatorKey,
		"--output",
		"json",
		"audit",
		"export",
		"--org",
		uuid.Must(uuid.NewV7()).String(),
		"--oldest",
		now.Add(-time.Hour).Format(time.RFC3339),
		"--latest",
		now.Add(time.Hour).Format(time.RFC3339),
		"--out",
		filepath.Join(t.TempDir(), "bundle"),
	)
	if run.err == nil || !strings.Contains(run.log, readerFixedMessage) {
		t.Fatalf(
			"audit export error = %v, want a failure and a log with %q\n%s",
			run.err,
			readerFixedMessage,
			run.output(),
		)
	}

	for _, forbidden := range readerMalformedCase.forbidden {
		if strings.Contains(run.output(), forbidden) {
			t.Fatalf("audit export exposed %q in output or logs:\n%s", forbidden, run.output())
		}
	}

	command := readerErrorCommand{args: []string{"audit", "export"}, rows: 1, storesFail: false}
	requireReaderErrorRows(t, ledger, readerMalformedCase, operatorID, command, run.output())
}

// TestAuditReaderErrorsOmitConnectionStrings runs ops audit consumer-offsets,
// ops audit dlq inspect, and ops audit dlq replay through the rendered ops tree
// with a malformed DSN, a slash in the password, a refused port, and a refused
// login. It checks returned errors, standard output, standard error, logs, and
// stored audit rows for forbidden text.
func TestAuditReaderErrorsOmitConnectionStrings(t *testing.T) {
	ledger := startNodeAuditLedger(t)
	parsed, err := mysql.ParseDSN(tidbtest.Engine.TiDB(t))
	if err != nil {
		t.Fatalf("parse the TiDB DSN: %v", err)
	}

	parsed.User = "nobody"
	parsed.Passwd = readerConnectSecret
	dsns := []readerErrorDSN{
		readerMalformedCase,
		{
			name:      "slash in the password",
			dsn:       readerSlashPasswordDSN,
			required:  readerConnectFailure,
			forbidden: []string{readerConnectSecret},
		},
		{
			name:      "refused port",
			dsn:       readerRefusedPortDSN,
			required:  readerConnectFailure,
			forbidden: []string{readerConnectSecret},
		},
		{
			name:      "refused login",
			dsn:       parsed.FormatDSN(),
			required:  readerConnectFailure,
			forbidden: []string{readerConnectSecret},
		},
	}

	commands := []readerErrorCommand{
		{args: []string{"ops", "audit", "consumer-offsets"}, rows: 1, storesFail: false},
		{args: []string{"ops", "audit", "dlq", "inspect"}, rows: 1, storesFail: false},
		{
			args:       []string{"ops", "audit", "dlq", "replay", "--limit", "1"},
			rows:       1,
			storesFail: false,
		},
	}
	for _, command := range commands {
		for _, current := range dsns {
			operatorID := uuid.Must(uuid.NewV7())
			output := runReaderErrorCommand(t, ledger, current, operatorID, command)
			requireReaderErrorRows(t, ledger, current, operatorID, command, output)
		}
	}
}

// runReaderErrorCommand runs one command through the rendered ops tree, checks
// its error, output, and logs, and returns their combined text.
func runReaderErrorCommand(
	t *testing.T,
	ledger *nodeAuditLedger,
	current readerErrorDSN,
	operatorID uuid.UUID,
	command readerErrorCommand,
) string {
	t.Helper()
	cfg := *ledger.cfg
	cfg.AuditReaderDSN = current.dsn
	stdout, stderr, logs := &bytes.Buffer{}, &bytes.Buffer{}, &bytes.Buffer{}
	factory := cli.System(&cfg)
	factory.Out, factory.Err = stdout, stderr
	factory.SetAuditOutbox(tidbaudit.NewTiDBOutbox(ledger.admin))
	root := nodeAuditCommandRoot(factory)
	root.SetContext(t.Context())
	root.SetArgs(
		slices.Concat(
			[]string{
				"--execute",
				"--output",
				"json",
				"--operator-id",
				operatorID.String(),
				"--operator-email",
				readerErrorOperatorKey,
			},
			command.args,
		),
	)
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	runErr := root.Execute()
	slog.SetDefault(previousLogger)
	if runErr == nil {
		t.Fatalf("%v with the %s DSN succeeded, want an error", command.args, current.name)
	}

	combined := strings.Join(
		[]string{runErr.Error(), stdout.String(), stderr.String(), logs.String()},
		"\n",
	)

	for _, forbidden := range current.forbidden {
		if strings.Contains(combined, forbidden) {
			t.Fatalf(
				"%v with the %s DSN exposed %q in output or logs:\n%s",
				command.args,
				current.name,
				forbidden,
				combined,
			)
		}
	}

	if !strings.Contains(runErr.Error(), current.required) {
		t.Fatalf(
			"%v with the %s DSN returned %q, want %q",
			command.args,
			current.name,
			runErr,
			current.required,
		)
	}

	return combined
}
