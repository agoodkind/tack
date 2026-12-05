package servercli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/adapters/postgres"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/testenv"
)

// TestSeedCommandStoresSearchDecisionOnEverySeededDefinition runs `seed`
// through the audited command tree against the test ledger, the real
// operator outbox, and the test FoundationDB. Every definition the command
// stores for the seeded organization must declare search inclusion or
// exclusion when read back from FoundationDB.
func TestSeedCommandStoresSearchDecisionOnEverySeededDefinition(t *testing.T) {
	ledgerDSN := testenv.Ledger(t)
	clusterFile := testenv.FoundationDB(t)
	suffix := uuid.NewString()[:8]
	email := "seed-search-" + suffix + "@example.test"
	seedToken := uuid.NewString()
	t.Setenv("DATABASE_URL", ledgerDSN)
	t.Setenv("FDB_CLUSTER_FILE", clusterFile)
	t.Setenv("SEED_EMAIL", email)
	t.Setenv("SEED_NAME", "Seed Search Test")
	t.Setenv("SEED_ORG_SLUG", "seed-search-"+suffix)
	t.Setenv("SEED_API_TOKEN", seedToken)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	isolateSeedKeys(t, cfg, []byte("seed-search-test:"+suffix+":"))
	pool, err := pgxpool.New(t.Context(), ledgerDSN)
	if err != nil {
		t.Fatalf("open the ledger pool: %v", err)
	}

	t.Cleanup(pool.Close)

	output := &bytes.Buffer{}
	factory := cli.System(cfg)
	factory.Out = output
	factory.SetAuditOutbox(audit.NewPoolOutbox(pool))
	t.Cleanup(factory.CloseAuditOutbox)
	root := buildRoot(factory)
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
	printed, err := executeWithoutPrintedTokens(t, root.Execute, seedToken)
	if err != nil {
		t.Fatalf("seed: %v\n%s\n%s", err, output.String(), printed)
	}

	orgIDs, err := postgres.NewOrgMemberRepo(pool).ListOrgIDsForUser(
		t.Context(),
		userIDForEmail(email),
	)
	if err != nil || len(orgIDs) != 1 {
		t.Fatalf("seeded organizations of %s = %v, %v, want one", email, orgIDs, err)
	}

	stores, err := fdbadapter.NewStores(clusterFile, cfg.FDBTransactionTimeout, nil)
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

// seedTokenHeaders start the lines the seed prints before each bearer value.
var seedTokenHeaders = []string{"Production-mode API token", "Dev-mode bearer"}

// executeWithoutPrintedTokens captures seed output in a temporary file and
// replaces each bearer value after its header before returning the text.
// Test output must not expose bearer values.
func executeWithoutPrintedTokens(
	t *testing.T,
	execute func() error,
	seedToken string,
) (string, error) {
	t.Helper()
	capture, err := os.CreateTemp(t.TempDir(), "seed-stdout")
	if err != nil {
		t.Fatalf("create the seed output file: %v", err)
	}

	original := os.Stdout
	os.Stdout = capture
	runErr := execute()
	os.Stdout = original
	if err := capture.Close(); err != nil {
		t.Fatalf("close the seed output file: %v", err)
	}

	printed, err := os.ReadFile(capture.Name())
	if err != nil {
		t.Fatalf("read the seed output file: %v", err)
	}

	if bytes.Contains(printed, []byte(seedToken)) {
		t.Fatal("seed printed the configured API token")
	}

	lines := strings.Split(string(printed), "\n")
	for i := 1; i < len(lines); i++ {
		for _, header := range seedTokenHeaders {
			if strings.HasPrefix(lines[i-1], header) {
				lines[i] = "  [redacted test token]"
			}
		}
	}

	return strings.Join(lines, "\n"), runErr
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
