package integration_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/pressly/goose/v3"

	tidbmigration "goodkind.io/tack/adapters/tidb/migration"
	"goodkind.io/tack/ops/schemastatus"
	"goodkind.io/tack/testenv"
)

// applyFutureMigration applies the embedded migrations and one no-op
// migration numbered above them through goose.
func applyFutureMigration(t *testing.T, dsn string) {
	t.Helper()
	migrationsFS, err := tidbmigration.Migrations()
	if err != nil {
		t.Fatalf("open the embedded migrations: %v", err)
	}

	future := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationsFS, ".")
	if err != nil {
		t.Fatalf("list the embedded migrations: %v", err)
	}

	for _, entry := range entries {
		contents, err := fs.ReadFile(migrationsFS, entry.Name())
		if err != nil {
			t.Fatalf("read migration %s: %v", entry.Name(), err)
		}

		future[entry.Name()] = &fstest.MapFile{Data: contents}
	}

	contents, err := os.ReadFile(filepath.Join("testdata", "migrate_future.sql"))
	if err != nil {
		t.Fatalf("read the future migration: %v", err)
	}

	future[strconv.Itoa(migrateFutureVersion)+"_future.sql"] = &fstest.MapFile{Data: contents}
	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse the test database DSN: %v", err)
	}

	parsed.DBName = "tack"
	parsed.ParseTime = true
	parsed.Loc = time.UTC
	database, err := sql.Open("mysql", parsed.FormatDSN())
	if err != nil {
		t.Fatalf("open the test database: %v", err)
	}

	defer func() { _ = database.Close() }()
	provider, err := goose.NewProvider(goose.DialectMySQL, database, future)
	if err != nil {
		t.Fatalf("load the future migration set: %v", err)
	}

	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("apply migration %d: %v", migrateFutureVersion, err)
	}
}

func buildOperator(t *testing.T) string {
	t.Helper()

	return buildExecutable(t, "ops", "tack-ops")
}

func buildHTTPServer(t *testing.T) string {
	t.Helper()

	return buildExecutable(t, "server", "server")
}

func buildExecutable(t *testing.T, module, command string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", module))
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}

	binary := filepath.Join(t.TempDir(), command)
	build := exec.CommandContext(
		t.Context(),
		"go",
		"build",
		"-buildvcs=false",
		"-tags=fdb",
		"-o",
		binary,
		"./cmd/"+command,
	)
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/%s: %v\n%s", command, err, output)
	}

	return binary
}

// run runs `migrate` with args in JSON output mode and returns stdout, or
// stdout and stderr together when the command fails. Audit records use a separate ledger.
func (command migrateCommand) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	process := exec.CommandContext(
		t.Context(),
		command.binary,
		append(
			[]string{
				"--operator-service",
				command.service,
				"--output",
				"json",
				"migrate",
			},
			args...,
		)...,
	)
	process.Env = append(
		os.Environ(),
		"FDB_CLUSTER_FILE="+testenv.FoundationDB(t),
		"DATABASE_URL="+command.dsn,
		"AUDIT_OPERATOR_DSN="+command.auditDSN,
		"LOG_DISABLE_STDOUT=true",
		"LOG_JSON_FILE="+filepath.Join(command.logDir, "tack.json"),
		"LOG_TEXT_FILE="+filepath.Join(command.logDir, "tack.log"),
	)
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	process.Stdout, process.Stderr = stdout, stderr
	if err := process.Run(); err != nil {
		return stdout.String() + stderr.String(), err
	}

	return stdout.String(), nil
}

// status returns the decoded status and its compact JSON payload.
func (command migrateCommand) status(t *testing.T) (schemastatus.Status, []byte) {
	t.Helper()
	output, err := command.run(t)
	if err != nil {
		t.Fatalf("migrate dry run: %v\n%s", err, output)
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		t.Fatalf("decode the dry run output: %v\n%s", err, output)
	}

	var payload bytes.Buffer
	if err := json.Compact(&payload, envelope.Result); err != nil {
		t.Fatalf("compact the migration status: %v", err)
	}

	var status schemastatus.Status
	if err := json.Unmarshal(envelope.Result, &status); err != nil {
		t.Fatalf("decode the migration status: %v", err)
	}

	return status, payload.Bytes()
}

func migrationTableExists(t *testing.T, dsn string) bool {
	t.Helper()
	present, _, err := tidbmigration.AppliedVersion(t.Context(), dsn)
	if err != nil {
		t.Fatalf("check for goose_db_version: %v", err)
	}

	return present
}
