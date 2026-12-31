package integration

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	auditadapter "goodkind.io/tack/adapters/kafka"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	auditconsumer "goodkind.io/tack/audit-consumer"
	"goodkind.io/tack/audit-consumer/auditrelay"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/testenv"
)

// ledgerVerbsDeadline bounds the wait for the consumer to project the
// recorded ledger verb events.
const ledgerVerbsDeadline = 90 * time.Second

// recordedLedgerVerbs lists the verbs in the seed report. Host ledger
// commands and service jobs record these verbs. ops qa datagen cannot run
// those commands or jobs. The test records one system-organization event per
// verb.
var recordedLedgerVerbs = []audit.Verb{
	audit.VerbOpsBackupRetention,
	audit.VerbOpsLedgerNodePrepare,
	audit.VerbOpsLedgerNodeWait,
	audit.VerbOpsLedgerBootstrapWait,
	audit.VerbOpsLedgerAuditBootstrap,
	audit.VerbSearchIndexStructure,
	audit.VerbSearchAccessRolloutPhase,
	audit.VerbSearchModelRepair,
	audit.VerbAuditPartitionMaintain,
	audit.VerbNodeSubtreeDeleteResume,
}

type datagenSeedLedgerVerbsOutput struct {
	Result struct {
		ManifestVerification *struct {
			audit.ManifestVerification
			OrgID     uuid.UUID `json:"org_id"`
			EventID   uuid.UUID `json:"event_id"`
			RequestID string    `json:"request_id"`
		} `json:"manifest_verification"`
		LedgerVerbs struct {
			Verbs []struct {
				Verb          string `json:"verb"`
				Rows          int64  `json:"rows"`
				LatestEventAt string `json:"latest_event_time"`
			} `json:"verbs"`
		} `json:"ledger_verbs"`
	} `json:"result"`
}

// TestDatagenSeedReportsHostOnlyLedgerVerbs runs `ops qa datagen seed
// --commit` through the audited command tree before any ledger verb row
// exists and requires the report to list all verbs from host ledger
// commands and service jobs with zero rows.
// It then records one system-organization event per verb through the
// production Kafka recorder and the real audit consumer, seeds again, and
// requires each verb with at least one row and a latest event time.
func TestDatagenSeedReportsHostOnlyLedgerVerbs(t *testing.T) {
	ctx := t.Context()
	adminDSN := tidbtest.Engine.TiDB(t)
	t.Setenv("DATABASE_URL", adminDSN)
	t.Setenv("FDB_CLUSTER_FILE", testenv.FoundationDB(t))
	brokers := testenv.Kafka(t)
	admin := tidbtest.Engine.TiDBPool(t, adminDSN)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cfg.AuditReaderDSN = readerLoginDSN(t, admin, adminDSN)
	cfg.AuditKafkaBrokers = brokers
	cfg.AuditKafkaTopic = "audit.ledger-verbs-test-" + uuid.NewString()[:8]
	cfg.DatagenAllowTarget = "local"
	consumer, err := auditconsumer.NewTiDBConsumer(
		ctx,
		auditadapter.ConsumerConfig{
			Brokers:      []string{brokers},
			Topic:        cfg.AuditKafkaTopic,
			GroupID:      "tack-ledger-verbs-test-" + uuid.NewString()[:8],
			BatchSize:    32,
			PollInterval: 100 * time.Millisecond,
		},
		admin,
	)
	if err != nil {
		t.Fatalf("start the audit consumer: %v", err)
	}

	consumer.Start(ctx)
	t.Cleanup(func() { _ = consumer.Close() })
	relay, err := auditrelay.OpenTiDB(
		ctx,
		auditrelay.Config{
			Brokers:               []string{brokers},
			Topic:                 cfg.AuditKafkaTopic,
			FDBClusterFile:        cfg.FDBClusterFile,
			FDBTransactionTimeout: 10 * time.Second,
			PollInterval:          100 * time.Millisecond,
			BatchSize:             64,
		},
		admin,
	)
	if err != nil {
		t.Fatalf("open the audit relay: %v", err)
	}

	relay.Relay.Start(ctx)
	t.Cleanup(func() {
		_ = relay.Relay.Close()
	})

	first := runDatagenSeedCommit(t, cfg, admin)
	for verb, rows := range ledgerVerbRows(t, first) {
		if rows != 0 {
			t.Fatalf("verb %s rows = %d before any row was recorded, want 0", verb, rows)
		}
	}

	recordLedgerVerbEvents(t, cfg)
	waitForLedgerVerbRows(t, cfg)

	second := runDatagenSeedCommit(t, cfg, admin)
	for verb, rows := range ledgerVerbRows(t, second) {
		if rows < 1 {
			t.Fatalf("verb %s rows = %d after one row was recorded, want at least 1", verb, rows)
		}
	}

	if first.Result.ManifestVerification.RequestID == second.Result.ManifestVerification.RequestID ||
		first.Result.ManifestVerification.EventID == second.Result.ManifestVerification.EventID {
		t.Fatal("repeated seeds selected the same read event")
	}
}

// ledgerVerbRows checks that the seed result lists exactly the verbs in
// recordedLedgerVerbs. It requires a latest event time for each verb with rows
// and returns each verb's row count.
func ledgerVerbRows(t *testing.T, output datagenSeedLedgerVerbsOutput) map[string]int64 {
	t.Helper()
	rows := map[string]int64{}
	if output.Result.ManifestVerification == nil ||
		!output.Result.ManifestVerification.PayloadVerified {
		t.Fatalf(
			"manifest verification = %+v, want verified payloads",
			output.Result.ManifestVerification,
		)
	}

	for _, verb := range output.Result.LedgerVerbs.Verbs {
		rows[verb.Verb] = verb.Rows
		if verb.Rows > 0 && verb.LatestEventAt == "" {
			t.Fatalf("verb %s has %d rows and no latest event time", verb.Verb, verb.Rows)
		}
	}

	for _, verb := range recordedLedgerVerbs {
		if _, listed := rows[string(verb)]; !listed || len(rows) != len(recordedLedgerVerbs) {
			t.Fatalf(
				"ledger verbs = %+v, want %d rows with one row for each host ledger command and service job verb; verb %s listed = %t",
				output.Result.LedgerVerbs.Verbs,
				len(recordedLedgerVerbs),
				verb,
				listed,
			)
		}
	}

	return rows
}

// runDatagenSeedCommit runs `ops qa datagen seed --commit` once through the
// audited command tree with the real SQL outbox and decodes its result.
func runDatagenSeedCommit(
	t *testing.T,
	cfg *config.Config,
	pool *sql.DB,
) datagenSeedLedgerVerbsOutput {
	t.Helper()
	output := &bytes.Buffer{}
	factory := cli.System(cfg)
	factory.Out = output
	factory.SetAuditOutbox(tidbaudit.NewTiDBOutbox(pool))
	t.Cleanup(factory.CloseAuditOutbox)
	root := searchCommandRoot(factory)
	root.SetContext(t.Context())
	root.SetArgs([]string{
		"--execute",
		"--output",
		"json",
		"--operator-id",
		"019dd226-440e-729a-a442-281aaf73ca32",
		"--operator-email",
		"operator@example.com",
		"--operator-name",
		"Ledger Verbs Test",
		"ops",
		"qa",
		"datagen",
		"seed",
		"--commit",
	})
	if err := root.Execute(); err != nil {
		t.Fatalf("ops qa datagen seed --commit: %v\n%s", err, output.String())
	}

	var decoded datagenSeedLedgerVerbsOutput
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil {
		t.Fatalf("decode the seed output %q: %v", output.String(), err)
	}

	verification := decoded.Result.ManifestVerification
	if verification == nil || verification.RequestID == "" {
		t.Fatalf("seed verification = %+v", verification)
	}

	readerPool := tidbtest.Engine.TiDBPool(t, cfg.AuditReaderDSN)
	reader, err := tidbaudit.NewTiDBReader(t.Context(), readerPool)
	if err != nil {
		t.Fatalf("open audit reader: %v", err)
	}
	defer reader.Close()
	row, err := reader.GetByID(t.Context(), verification.EventID)
	if err != nil || row.OrgID != verification.OrgID ||
		row.Context.RequestID != verification.RequestID ||
		row.Context.Tool != "tack_describe_workspace" {
		t.Fatalf("selected seed read does not match its request: row %+v, error %v", row, err)
	}

	return decoded
}
