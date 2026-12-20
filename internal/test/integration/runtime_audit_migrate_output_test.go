package integration_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/uuid"

	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/testenv"
)

// TestRuntimeAuditMigrateOutputFailure runs the built server binary with
// `migrate --execute --to 5` against a TiDB database at version 3.
// The process standard output is a read-only file, and the result write
// fails after the migrations commit. The test requires the database at
// version 5, a recorded migration step, and the recorded command attempt.
func TestRuntimeAuditMigrateOutputFailure(t *testing.T) {
	dsn := testenv.StartEmptyTiDB(t)
	clusterFile := testenv.FoundationDB(t)
	if err := tidbmigration.MigrateTo(t.Context(), dsn, migrateTiDBStartVersion); err != nil {
		t.Fatalf("migrating the empty TiDB database to %d failed: %v", migrateTiDBStartVersion, err)
	}

	binary := buildMigrateServer(t)
	unwritable, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("opening %s for reading failed: %v", os.DevNull, err)
	}

	t.Cleanup(func() { _ = unwritable.Close() })
	operator := uuid.Must(uuid.NewV7())
	logDir := t.TempDir()
	process := exec.CommandContext(
		context.WithoutCancel(t.Context()),
		binary,
		"--operator-id",
		operator.String(),
		"--operator-email",
		outcomeOperatorEmail,
		"migrate",
		"--execute",
		"--to",
		strconv.Itoa(migrateOutcomeTarget),
	)
	process.Env = append(
		os.Environ(),
		"TACK_SQL_BACKEND="+config.SQLBackendTiDB,
		"DATABASE_URL="+dsn,
		"FDB_CLUSTER_FILE="+clusterFile,
		"AUDIT_OPERATOR_DSN="+dsn,
		"LOG_DISABLE_STDOUT=true",
		"LOG_JSON_FILE="+filepath.Join(logDir, "tack.json"),
		"LOG_TEXT_FILE="+filepath.Join(logDir, "tack.log"),
	)
	var stderr bytes.Buffer
	process.Stdout, process.Stderr = unwritable, &stderr
	if err := process.Run(); err == nil {
		t.Fatalf(
			"migrate succeeded although its standard output was read-only:\n%s",
			stderr.String(),
		)
	}

	present, appliedVersion, err := tidbmigration.AppliedVersion(t.Context(), dsn)
	if err != nil || !present || appliedVersion != migrateOutcomeTarget {
		t.Fatalf(
			"the database is at version %d (present %t, read error %v) instead of %d",
			appliedVersion,
			present,
			err,
			migrateOutcomeTarget,
		)
	}

	events := fdbOutboxVerbEvents(t, clusterFile, audit.VerbDatabaseMigrate, operator)
	intents := eventsInPhase(events, audit.PhaseAttempt, uuid.Nil)
	if len(intents) != 1 {
		t.Fatalf("migrate recorded %d intents instead of 1", len(intents))
	}

	operationID := intents[0].Context.OperationID
	steps := eventsInPhase(events, audit.PhaseAttempt, operationID)
	if len(steps) != 1 || steps[0].Outcome != audit.OutcomeAttempted {
		t.Fatalf(
			"migrate recorded %d step results; the test requires one completed step result",
			len(steps),
		)
	}

	requireCompletedResult(t, events, operationID)
}
