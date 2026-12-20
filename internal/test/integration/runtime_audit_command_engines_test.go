package integration_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/testenv"
)

const reindexServingIndex = "node-pages-1"

// testSearchReindexOutcomes runs the ops search reindex dry run, which must
// record its read, and then runs the command twice against a serving index in
// FoundationDB. The first run records the replacement it began with a nonzero
// generation, and the replacement record stores the operation of that run.
// The command refuses the second run because that replacement is in progress.
func testSearchReindexOutcomes(t *testing.T) {
	clusterFile := testenv.FoundationDB(t)
	prefix := append([]byte("tack-test:"), []byte(uuid.NewString())...)
	fdbadapter.SetTestPrefix(prefix)
	t.Cleanup(func() { clearReadPrefix(t, clusterFile, prefix) })
	stores, err := fdbadapter.NewStores(clusterFile, 5*time.Second)
	if err != nil {
		t.Fatalf("opening FoundationDB stores failed: %v", err)
	}

	if err := stores.InitializeSearchIndex(t.Context(), reindexServingIndex); err != nil {
		t.Fatalf("recording the serving search index failed: %v", err)
	}

	t.Setenv("OPENSEARCH_SHARDS", "1")
	t.Setenv("OPENSEARCH_ROUTING_SHARDS", "24")
	t.Setenv("OPENSEARCH_REPLICAS", "0")
	pool := ledgerAdminPool(t)
	cfg := &config.Config{
		SQLBackend:            config.SQLBackendTiDB,
		DatabaseURL:           testenv.TiDB(t),
		FDBClusterFile:        clusterFile,
		FDBTransactionTimeout: 5 * time.Second,
	}
	requireSearchPreviewRead(t, cfg, pool, audit.VerbOpsSearchReindex, "ops", "search", "reindex")
	operatorID := uuid.Must(uuid.NewV7())

	for range 2 {
		if output, err := runOpsCommand(
			t,
			cfg,
			pool,
			"--execute",
			"--operator-id",
			operatorID.String(),
			"--operator-email",
			outcomeOperatorEmail,
			"ops",
			"search",
			"reindex",
		); err != nil {
			t.Fatalf("search reindex failed: %v\n%s", err, output)
		}
	}

	events := outboxEventsByQuery(
		t,
		pool,
		"runtime_audit_verb_outbox.sql",
		string(audit.VerbOpsSearchReindex),
		operatorID.String(),
	)
	intents := eventsInPhase(events, audit.PhaseAttempt, uuid.Nil)
	if len(intents) != 2 {
		t.Fatalf("reindex recorded %d intents instead of 2", len(intents))
	}

	first, second := intents[0].Context.OperationID, intents[1].Context.OperationID
	if steps := eventsInPhase(events, audit.PhaseAttempt, first); len(steps) != 1 {
		t.Fatalf("the first reindex recorded %d step attempts instead of 1", len(steps))
	}

	rebuild, found, err := stores.SearchRebuilds(clock.Wall{}).CurrentRebuild(t.Context())
	if err != nil || !found {
		t.Fatalf("reading the index replacement failed or found none (found %t): %v", found, err)
	}

	requireInitiation(t, "index replacement", rebuild.Initiation, first, operatorID)
	requireCompletedResult(t, eventsOfOperation(events, first), first)
	if steps := eventsInPhase(events, audit.PhaseAttempt, second); len(steps) != 0 {
		t.Fatalf("the second reindex recorded %d step intents instead of 0", len(steps))
	}

	requireOnlyResult(
		t,
		eventsOfOperation(events, second),
		audit.OutcomeRefused,
		"replacement_in_progress",
	)
}
