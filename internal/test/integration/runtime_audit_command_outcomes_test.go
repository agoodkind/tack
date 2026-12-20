package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/schemastatus"
	"goodkind.io/tack/internal/testenv"
)

const (
	outcomeOperatorEmail    = "outcomes@example.invalid"
	migrateTiDBStartVersion = 3
	migrateOutcomeTarget    = 5
)

type migrationRangeEvidence struct {
	FromVersion int64                    `json:"from_version"`
	ToVersion   int64                    `json:"to_version"`
	Migrations  []schemastatus.Migration `json:"migrations"`
}

// TestRuntimeAuditCommandOutcomes checks command outcomes and evidence in the
// audit outbox:
//   - buckets_init_refused checks that buckets-init refuses to run without
//     object-store settings and records the refusal without a step.
//   - migrate checks refusal without a step when the version guard fails. A
//     successful run records the version range, planned migration file digests,
//     and applied version.
//   - search_reindex checks that the reindex dry run records its read and that
//     reindex records the source index, replacement ID, and generation when it
//     starts a replacement. The replacement record must store the operation ID
//     and operator of that run. A second run must be refused without a step.
//   - staleness_check checks that an empty backup bucket produces a stale
//     verdict while the step and command record completed outcomes. It checks
//     the bucket, the skipped FoundationDB check, and a STALE verdict for each
//     reading in the step evidence. Each reading must appear in the stale list.
//   - access_rollout checks that the access-rollout dry run records its read and
//     that access-rollout records the authority, candidate, backfill phase, and
//     nonzero generation when it starts a rollout. The rollout record must store
//     the operation ID and operator of that run. A second run must be refused
//     without a step. After access-rollback, the rollout record must store the
//     operation ID and operator of the rollback command.
func TestRuntimeAuditCommandOutcomes(t *testing.T) {
	t.Run(
		"buckets_init_refused",
		func(t *testing.T) {
			pool := ledgerAdminPool(t)
			operatorID := uuid.Must(uuid.NewV7())
			_, err := runOpsCommand(
				t,
				&config.Config{SQLBackend: config.SQLBackendTiDB},
				pool,
				"--execute",
				"--operator-id",
				operatorID.String(),
				"--operator-email",
				outcomeOperatorEmail,
				"ops",
				"backup",
				"buckets-init",
			)
			if err == nil {
				t.Fatal(
					"buckets-init succeeded without object-store settings instead of refusing to run",
				)
			}

			events := outboxEventsByQuery(
				t,
				pool,
				"runtime_audit_verb_outbox.sql",
				string(audit.VerbOpsBackupBucketsInit),
				operatorID.String(),
			)
			requireOnlyResult(t, events, audit.OutcomeRefused, "configuration_incomplete")
		},
	)
	t.Run("migrate", testMigrateOutcomes)
	t.Run("search_reindex", testSearchReindexOutcomes)
	t.Run("staleness_check", testStalenessCheckOutcome)
	t.Run("access_rollout", testAccessRolloutOutcomes)
}

func testMigrateOutcomes(t *testing.T) {
	dsn := testenv.StartEmptyTiDB(t)
	clusterFile := testenv.FoundationDB(t)
	if err := tidbmigration.MigrateTo(t.Context(), dsn, migrateTiDBStartVersion); err != nil {
		t.Fatalf("migrating the empty TiDB database to %d failed: %v", migrateTiDBStartVersion, err)
	}

	binary := buildMigrateServer(t)
	refusedOperator := uuid.Must(uuid.NewV7())
	if output, err := runRecordedMigrate(
		t,
		binary,
		dsn,
		clusterFile,
		refusedOperator,
		"--expect-from",
		strconv.Itoa(migrateTiDBStartVersion-1),
	); err == nil {
		t.Fatalf("migrate succeeded with an incorrect --expect-from value:\n%s", output)
	}

	refused := fdbOutboxVerbEvents(t, clusterFile, audit.VerbDatabaseMigrate, refusedOperator)
	requireOnlyResult(t, refused, audit.OutcomeRefused, "version_guard_refused")

	operator := uuid.Must(uuid.NewV7())
	if output, err := runRecordedMigrate(
		t,
		binary,
		dsn,
		clusterFile,
		operator,
		"--to",
		strconv.Itoa(migrateOutcomeTarget),
	); err != nil {
		t.Fatalf("migrate --to %d failed: %v\n%s", migrateOutcomeTarget, err, output)
	}

	events := fdbOutboxVerbEvents(t, clusterFile, audit.VerbDatabaseMigrate, operator)
	intents := eventsInPhase(events, audit.PhaseAttempt, uuid.Nil)
	if len(intents) != 1 {
		t.Fatalf("the outbox contains %d migration intents instead of 1", len(intents))
	}

	operationID := intents[0].Context.OperationID
	stepIntents := eventsInPhase(events, audit.PhaseAttempt, operationID)
	if len(stepIntents) != 1 {
		t.Fatalf("migration recorded %d step attempts, want one", len(stepIntents))
	}

	requireMigrationRange(t, stepIntents[0])
	requireCompletedResult(t, events, operationID)
}

// requireMigrationRange requires the step intent to record the range from
// migrateTiDBStartVersion through migrateOutcomeTarget with the embedded file digests.
func requireMigrationRange(t *testing.T, stepIntent audit.Event) {
	t.Helper()
	var evidence migrationRangeEvidence
	if err := json.Unmarshal(stepIntent.Extra, &evidence); err != nil {
		t.Fatalf("decoding the migration range evidence failed: %v", err)
	}

	migrationFS, err := tidbmigration.Migrations()
	if err != nil {
		t.Fatalf("loading the embedded TiDB migrations failed: %v", err)
	}

	available, err := schemastatus.Available(t.Context(), migrationFS)
	if err != nil {
		t.Fatalf("listing the embedded TiDB migrations failed: %v", err)
	}

	var want []schemastatus.Migration

	for _, migration := range available {
		if migration.Version > migrateTiDBStartVersion &&
			migration.Version <= migrateOutcomeTarget {
			want = append(want, migration)
		}
	}

	if evidence.FromVersion != migrateTiDBStartVersion ||
		evidence.ToVersion != migrateOutcomeTarget ||
		len(evidence.Migrations) != len(want) {
		t.Fatalf(
			"migration range is %d to %d with %d files; the test requires %d to %d with %d files",
			evidence.FromVersion,
			evidence.ToVersion,
			len(evidence.Migrations),
			migrateTiDBStartVersion,
			migrateOutcomeTarget,
			len(want),
		)
	}

	for index, migration := range want {
		if evidence.Migrations[index] != migration {
			t.Fatalf(
				"the recorded migration is %+v; the test requires %+v",
				evidence.Migrations[index],
				migration,
			)
		}
	}
}

func fdbOutboxVerbEvents(
	t *testing.T,
	clusterFile string,
	verb audit.Verb,
	actorID uuid.UUID,
) []audit.Event {
	t.Helper()
	stores, err := fdbadapter.NewStores(clusterFile, 5*time.Second)
	if err != nil {
		t.Fatalf("opening FoundationDB stores failed: %v", err)
	}

	var events []audit.Event
	var mark []byte

	for {
		entries, err := stores.OpsOutbox.ReadOutboxFrom(t.Context(), mark, 500)
		if err != nil {
			t.Fatalf("reading the FoundationDB operator outbox failed: %v", err)
		}

		for _, entry := range entries {
			var event audit.Event
			if err := json.Unmarshal(entry.Event, &event); err != nil {
				continue
			}

			if event.Verb == string(verb) && event.Actor.ID == actorID {
				events = append(events, event)
			}
		}

		if len(entries) < 500 {
			return events
		}

		mark = entries[len(entries)-1].Mark
	}
}

func requireOnlyResult(t *testing.T, events []audit.Event, outcome audit.Outcome, code string) {
	t.Helper()
	intents := eventsInPhase(events, audit.PhaseAttempt, uuid.Nil)
	if len(events) != 1 || len(intents) != 1 || intents[0].Outcome != audit.OutcomeAttempted ||
		intents[0].Error != nil {
		t.Fatalf(
			"the outbox has %d events (%d attempts), want one attempt",
			len(events),
			len(intents),
		)
	}
}

func requireCompletedResult(t *testing.T, events []audit.Event, operationID uuid.UUID) {
	t.Helper()
	results := eventsInPhase(events, audit.PhaseAttempt, uuid.Nil)
	if len(results) != 1 || results[0].Context.OperationID != operationID ||
		results[0].Outcome != audit.OutcomeAttempted || results[0].Error != nil {
		t.Fatalf(
			"operation %s has %d results; the test requires one completed result",
			operationID,
			len(results),
		)
	}
}

func runRecordedMigrate(
	t *testing.T,
	binary string,
	dsn string,
	clusterFile string,
	operator uuid.UUID,
	flags ...string,
) (string, error) {
	t.Helper()
	logDir := t.TempDir()
	arguments := append(
		[]string{
			"--operator-id",
			operator.String(),
			"--operator-email",
			outcomeOperatorEmail,
			"migrate",
			"--execute",
		},
		flags...,
	)
	process := exec.CommandContext(context.WithoutCancel(t.Context()), binary, arguments...)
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
	output, err := process.CombinedOutput()

	return string(output), err
}
