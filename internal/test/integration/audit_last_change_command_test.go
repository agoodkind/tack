package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/testenv"
)

// operatorReadRow is the action, outcome, and error code of one ledger row of
// an operator.
type operatorReadRow struct {
	Action  string
	Outcome string
	Code    string
}

// builtAuditRun contains the standard output, standard error, text log, and
// exit error from one built server process.
type builtAuditRun struct {
	stdout string
	stderr string
	log    string
	err    error
}

// output returns the captured stdout, stderr, and text log for a failure
// message.
func (run builtAuditRun) output() string {
	return "stdout:\n" + run.stdout + "\nstderr:\n" + run.stderr + "\nlog:\n" + run.log
}

// readerDSNVariables lists the environment variables that can set the
// reader DSN, directly or through a secret file reference.
var readerDSNVariables = []string{"AUDIT_READER_DSN", "AUDIT_READER_DSN_FILE"}

// lastChangeCommand runs audit last-change for nodeID as operatorID through
// builtAuditCommand.
func lastChangeCommand(
	t *testing.T,
	readerDSN string,
	operatorID uuid.UUID,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	oldest time.Time,
	latest time.Time,
) builtAuditRun {
	t.Helper()

	return builtAuditCommand(
		t,
		readerDSN,
		"--execute",
		"--operator-id",
		operatorID.String(),
		"--operator-email",
		"last-change@example.test",
		"--output",
		"json",
		"audit",
		"last-change",
		"--org",
		orgID.String(),
		"--entity-id",
		nodeID.String(),
		"--oldest",
		oldest.UTC().Format(time.RFC3339),
		"--latest",
		latest.UTC().Format(time.RFC3339),
	)
}

// builtAuditCommand runs args through the built server. It removes inherited
// reader DSN variables and sets AUDIT_READER_DSN only when readerDSN is not
// empty. The command logs its error to the text log, and LOG_DISABLE_STDOUT
// keeps log lines out of standard output.
func builtAuditCommand(t *testing.T, readerDSN string, args ...string) builtAuditRun {
	t.Helper()
	tidbDSN := testenv.TiDB(t)
	logs := t.TempDir()
	textLog := filepath.Join(logs, "tack.log")
	process := exec.CommandContext(t.Context(), buildMigrateServer(t), args...)

	environment := make([]string, 0, len(os.Environ())+9)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !slices.Contains(readerDSNVariables, name) {
			environment = append(environment, entry)
		}
	}

	environment = append(
		environment,
		"TACK_SQL_BACKEND="+config.SQLBackendTiDB,
		"DATABASE_URL="+tidbDSN,
		"FDB_CLUSTER_FILE="+testenv.FoundationDB(t),
		"ENV=development",
		"AUDIT_OPERATOR_DSN="+tidbDSN,
		"LOG_DISABLE_STDOUT=true",
		"LOG_JSON_FILE="+filepath.Join(logs, "tack.json"),
		"LOG_TEXT_FILE="+textLog,
	)
	if readerDSN != "" {
		environment = append(environment, "AUDIT_READER_DSN="+readerDSN)
	}

	process.Env = environment
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	process.Stdout, process.Stderr = stdout, stderr
	err := process.Run()
	logged, readErr := os.ReadFile(textLog)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		t.Fatalf("read the command log %s: %v", textLog, readErr)
	}

	return builtAuditRun{
		stdout: stdout.String(),
		stderr: stderr.String(),
		log:    string(logged),
		err:    err,
	}
}

// runLastChange runs `audit last-change` for issueID through the built server
// with the audit_reader login of ledger and decodes the result.
func runLastChange(
	t *testing.T,
	ledger *nodeAuditLedger,
	orgID uuid.UUID,
	issueID uuid.UUID,
	oldest time.Time,
	latest time.Time,
) lastChangeReport {
	t.Helper()
	run := lastChangeCommand(
		t,
		ledger.cfg.AuditReaderDSN,
		uuid.Must(uuid.NewV7()),
		orgID,
		issueID,
		oldest,
		latest,
	)
	if run.err != nil {
		t.Fatalf("audit last-change failed: %v\n%s", run.err, run.output())
	}

	var envelope struct {
		Result lastChangeReport `json:"result"`
	}
	if err := json.Unmarshal([]byte(run.stdout), &envelope); err != nil {
		t.Fatalf("decode the audit last-change output: %v\n%s", err, run.output())
	}

	return envelope.Result
}

// ledgerLoginDSN creates a disposable TiDB user granted baseRole and returns
// the ledger admin DSN with the credentials of that login.
func ledgerLoginDSN(t *testing.T, ledger *nodeAuditLedger, baseRole string) string {
	t.Helper()

	return roleLoginDSN(t, ledger.admin, ledger.adminDSN, baseRole)
}

// waitForOperatorRows polls the ledger until it contains want rows with
// operatorID as the actor and returns them in event time order. Each failure
// message ends with commandOutput, the captured output of the command run.
func waitForOperatorRows(
	t *testing.T,
	ledger *nodeAuditLedger,
	operatorID uuid.UUID,
	want int,
	commandOutput string,
) []operatorReadRow {
	t.Helper()
	deadline := clock.Now().Add(nodeAuditDeadline)
	statement := readTestSQL(t, "last_change_operator_rows.sql")

	for {
		rows, err := ledger.admin.QueryContext(t.Context(), statement, operatorID[:])
		if err != nil {
			t.Fatalf("read the ledger rows of operator %s: %v\n%s", operatorID, err, commandOutput)
		}

		var found []operatorReadRow

		for rows.Next() {
			var row operatorReadRow
			if err := rows.Scan(&row.Action, &row.Outcome, &row.Code); err != nil {
				_ = rows.Close()
				t.Fatalf("scan a ledger row of operator %s: %v\n%s", operatorID, err, commandOutput)
			}

			found = append(found, row)
		}

		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatalf("iterate ledger rows of operator %s: %v\n%s", operatorID, err, commandOutput)
		}

		_ = rows.Close()
		if len(found) >= want {
			return found
		}

		if clock.Now().After(deadline) {
			t.Fatalf(
				"ledger rows of operator %s after %s = %+v, want %d\n%s",
				operatorID,
				nodeAuditDeadline,
				found,
				want,
				commandOutput,
			)
		}

		time.Sleep(nodeAuditPollInterval)
	}
}
