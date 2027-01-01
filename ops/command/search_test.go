package command

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/adapters/tidb"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/testenv"
)

// TestSeedCommandStoresSearchDecisionOnEverySeededDefinition runs `seed`
// through the audited command tree against the test TiDB ledger, the real
// operator outbox, and the test FoundationDB. Every definition the command
// stores for the seeded organization must declare search inclusion or
// exclusion when read back from FoundationDB.
func TestSeedCommandStoresSearchDecisionOnEverySeededDefinition(t *testing.T) {
	ledgerDSN := tidbtest.Engine.TiDB(t)
	clusterFile := testenv.FoundationDB(t)
	suffix := uuid.NewString()[:8]
	email := "seed-search-" + suffix + "@example.test"
	t.Setenv("DATABASE_URL", ledgerDSN)
	t.Setenv("FDB_CLUSTER_FILE", clusterFile)
	t.Setenv("SEED_EMAIL", email)
	t.Setenv("SEED_NAME", "Seed Search Test")
	t.Setenv("SEED_API_TOKEN", "")
	t.Setenv("SEED_ORG_SLUG", "seed-search-"+suffix)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	isolateSeedKeys(t, cfg, []byte("seed-search-test:"+suffix+":"))
	pool := tidbtest.Engine.TiDBPool(t, ledgerDSN)

	output := &bytes.Buffer{}
	factory := cli.System(cfg)
	factory.Out = output
	factory.SetAuditOutbox(tidbaudit.NewTiDBOutbox(pool))
	t.Cleanup(factory.CloseAuditOutbox)
	root := New(factory)
	root.SetContext(t.Context())
	root.SetArgs([]string{
		"--execute",
		"--operator-id",
		"019dd226-440e-729a-a442-281aaf73ca30",
		"--operator-email",
		"operator@example.com",
		"seed",
		"--allow-reseed",
	})

	for _, test := range []struct {
		suppliedToken string
		wantTokens    int
	}{
		{suppliedToken: "", wantTokens: 0},
		{suppliedToken: uuid.NewString(), wantTokens: 1},
	} {
		cfg.SeedAPIToken = test.suppliedToken
		output.Reset()
		requirePrivateSeedOutput(t, cfg, output, root.Execute)

		tokens, listErr := tidb.NewTokenRepo(pool).List(t.Context(), userIDForEmail(email))
		if listErr != nil || len(tokens) != test.wantTokens {
			t.Fatalf("seed stored %d tokens, want %d: %v", len(tokens), test.wantTokens, listErr)
		}
	}

	orgIDs, err := tidb.NewOrgMemberRepo(pool).ListOrgIDsForUser(t.Context(), userIDForEmail(email))
	if err != nil || len(orgIDs) != 1 {
		t.Fatalf("seeded organizations of %s = %v, %v, want one", email, orgIDs, err)
	}

	stores, err := fdbadapter.NewStores(clusterFile, cfg.FDBTransactionTimeout)
	if err != nil {
		t.Fatalf("open the stores: %v", err)
	}

	definitions, err := stores.PropertyDefs.List(t.Context(), orgIDs[0])
	if err != nil || len(definitions) == 0 {
		t.Fatalf("seeded definitions = %d, %v, want at least one", len(definitions), err)
	}

	for _, definition := range definitions {
		if definition.Search == nil {
			t.Fatalf("the seed stored definition %s without a search decision", definition.Name)
		}
	}

	t.Logf("the seed stored %d definitions, each with a search decision", len(definitions))
}

// Check direct writes to standard output as well as CLI output and logs.
func requirePrivateSeedOutput(
	t *testing.T,
	cfg *config.Config,
	output *bytes.Buffer,
	execute func() error,
) {
	t.Helper()
	capture, err := os.CreateTemp(t.TempDir(), "seed-stdout")
	if err != nil {
		t.Fatal(err)
	}

	original := os.Stdout
	logger := slog.Default()
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	os.Stdout = capture
	defer func() {
		os.Stdout = original
		slog.SetDefault(logger)
		_ = capture.Close()
	}()

	if err := execute(); err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	info, err := capture.Stat()
	if err != nil {
		t.Fatal(err)
	}

	if info.Size() != 0 {
		t.Fatal("seed bypassed its output writer")
	}

	for _, value := range []string{cfg.SeedAPIToken, userIDForEmail(cfg.SeedEmail).String()} {
		if value != "" &&
			(strings.Contains(output.String(), value) || strings.Contains(logs.String(), value)) {
			t.Fatal("seed exposed a bearer credential")
		}
	}
}

// isolateSeedKeys points every store of this process at prefix and clears
// the prefix when the test ends.
func isolateSeedKeys(t *testing.T, cfg *config.Config, prefix []byte) {
	t.Helper()
	fdbadapter.SetTestPrefix(prefix)
	t.Cleanup(func() {
		defer fdbadapter.SetTestPrefix(nil)
		database, err := fdbadapter.Open(cfg.FDBClusterFile, cfg.FDBTransactionTimeout)
		if err != nil {
			t.Errorf("open the database to clear %s: %v", prefix, err)

			return
		}

		keyRange, err := fdb.PrefixRange(prefix)
		if err != nil {
			t.Errorf("create the range of %s: %v", prefix, err)

			return
		}

		if _, err := database.Transact(func(tr fdb.Transaction) (any, error) {
			tr.ClearRange(keyRange)

			return nil, nil
		}); err != nil {
			t.Errorf("clear %s: %v", prefix, err)
		}
	})
}
