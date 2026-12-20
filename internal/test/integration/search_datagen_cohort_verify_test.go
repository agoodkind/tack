package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/adapters/search"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/datagen"
	appruntime "goodkind.io/tack/internal/runtime"
	"goodkind.io/tack/internal/test/integration"
	"goodkind.io/tack/internal/testenv"
)

const (
	cohortEngineMemoryBytes  int64 = 8 << 30
	cohortTransactionTimeout       = 5 * time.Second
)

// TestSearchDatagenVerifyCohort runs --verify-cohort through the audited
// command while production search workers index the cohort.
func TestSearchDatagenVerifyCohort(t *testing.T) {
	cfg := newCohortEngines(t)
	workers, err := appruntime.BuildGraph(integration.WithTestOperation(t, t.Context()), cfg)
	if err != nil {
		t.Fatalf("build worker graph: %v", err)
	}
	t.Cleanup(workers.Close)
	workers.StartSearchWorkers(integration.WithTestOperation(t, t.Context()))
	if refused, err := runCohortCommand(t, cfg, 1); err == nil || len(refused) != 0 {
		t.Fatalf("verify cohort without --commit: got %v; output=%s", err, refused)
	}
	output, err := runCohortCommand(t, cfg, clock.Now().UnixNano(), "--commit")
	if err != nil {
		t.Fatalf("verify cohort: %v; output=%s", err, output)
	}
	var envelope struct {
		Result struct {
			Verified bool                             `json:"verified"`
			Manifest datagen.SearchManifest           `json:"manifest"`
			Cohort   datagen.SearchCohortVerification `json:"cohort"`
		} `json:"result"`
	}
	if err := json.Unmarshal(output, &envelope); err != nil {
		t.Fatalf("decode cohort result: %v; output=%s", err, output)
	}
	cohort := envelope.Result.Cohort
	if !envelope.Result.Verified || !cohort.Verified || !cohort.WaitCompleted || len(
		cohort.Cases,
	) != len(envelope.Result.Manifest.Cases) {
		t.Fatalf("cohort verification differs: %+v", cohort)
	}
	for i, result := range cohort.Cases {
		declared := envelope.Result.Manifest.Cases[i]
		unexpected := result.Match == "exact" && result.Unexpected != 0
		if !result.Passed || result.Query != declared.Query || result.Returned <= 0 || unexpected {
			t.Fatalf("cohort case %q failed: %+v", declared.Query, result)
		}
		overLimit := declared.RankLimit > 0 && len(
			result.Ranks,
		) > 0 && slices.Max(result.Ranks) > declared.RankLimit
		if result.Match == "ranked_targets" && (len(
			result.Ranks,
		) == 0 || slices.Min(result.Ranks) < 1 || overLimit) {
			t.Fatalf(
				"cohort case %q ranks differ from limit %d: %+v",
				declared.Query,
				declared.RankLimit,
				result,
			)
		}
		t.Logf(
			"cohort case query=%q match=%s ranks=%v returned=%d wait=%s",
			result.Query,
			result.Match,
			result.Ranks,
			result.Returned,
			cohort.WaitDuration,
		)
	}
}

func newCohortEngines(t *testing.T) *config.Config {
	t.Helper()
	prefix := []byte("search-cohort-test:" + uuid.Must(uuid.NewV7()).String() + ":")
	return newCohortEnginesOn(t, testenv.FoundationDB(t), prefix)
}

// newCohortEnginesOn configures the cohort engines with the supplied
// FoundationDB cluster file and key prefix. A nil prefix skips prefix
// setup and range cleanup for tests that use unprefixed keys.
func newCohortEnginesOn(t *testing.T, cluster string, prefix []byte) *config.Config {
	t.Helper()
	engine := testenv.OpenSearchWithMemory(t, cohortEngineMemoryBytes)
	caPath := filepath.Join(t.TempDir(), "opensearch-ca.pem")
	if err := os.WriteFile(caPath, []byte(engine.CA), 0o600); err != nil {
		t.Fatalf("write OpenSearch CA: %v", err)
	}
	cursorKey := make([]byte, 32)
	if _, err := rand.Read(cursorKey); err != nil {
		t.Fatalf("generate cursor key: %v", err)
	}
	for name, value := range map[string]string{
		"TACK_SQL_BACKEND":                config.SQLBackendTiDB,
		"DATABASE_URL":                    testenv.TiDB(t),
		"FDB_CLUSTER_FILE":                cluster,
		"ENV":                             "production",
		"OPENSEARCH_ENDPOINT":             engine.Endpoint,
		"OPENSEARCH_CA":                   caPath,
		"OPENSEARCH_USERNAME":             engine.Username,
		"OPENSEARCH_PASSWORD":             engine.Password,
		"OPENSEARCH_PAGE_BYTES":           "128",
		"OPENSEARCH_WORKER_IDLE_INTERVAL": "50ms",
		"OPENSEARCH_SHARDS":               "1",
		"OPENSEARCH_ROUTING_SHARDS":       "24",
		"OPENSEARCH_REPLICAS":             "0",
		"OPENSEARCH_PUBLIC_ENABLED":       "true",
		"OPENSEARCH_CURSOR_KEY":           base64.StdEncoding.EncodeToString(cursorKey),
		"OPENSEARCH_RESPONSE_MAX_BYTES":   "16384",
		"AUTH_MEMBERSHIP_CACHE_LIFETIME":  "0s",
		"AUTH_TOKEN_CACHE_LIFETIME":       "0s",
	} {
		t.Setenv(name, value)
	}
	integration.ConfigureSearchMaintenance(t, engine)
	if prefix != nil {
		fdbadapter.SetTestPrefix(prefix)
		t.Cleanup(func() { clearCohortPrefix(t, cluster, prefix) })
	}
	stores, err := fdbadapter.NewStores(cluster, cohortTransactionTimeout)
	if err != nil {
		t.Fatalf("open search stores: %v", err)
	}
	stores.EnableSearchWork()
	settings := search.Config{
		Endpoint:       engine.Endpoint,
		CA:             engine.CA,
		Username:       engine.Username,
		Password:       engine.Password,
		RequestTimeout: 2 * time.Minute,
		MaxRetries:     1,
	}
	adapter, err := search.New(integration.WithTestOperation(t, t.Context()), settings)
	if err != nil {
		t.Fatalf("open search adapter: %v", err)
	}
	t.Cleanup(func() {
		_ = adapter.Close(context.WithoutCancel(integration.WithTestOperation(t, t.Context())))
	})
	baseClientAPI, err := opensearchapi.NewClient(opensearchapi.Config{
		Client: settings.ClientConfig(nil),
	})
	if err != nil {
		t.Fatalf("open OpenSearch client: %v", err)
	}
	model, err := adapter.Provision(integration.WithTestOperation(t, t.Context()))
	if err != nil {
		t.Fatalf("provision search model: %v", err)
	}
	index := "node-pages-" + uuid.Must(uuid.NewV7()).String()
	t.Cleanup(func() {
		request := &opensearchapi.IndicesDeleteReq{Indices: []string{index}}
		_, _ = baseClientAPI.Indices.Delete(
			context.WithoutCancel(integration.WithTestOperation(t, t.Context())),
			request,
		)
	})
	spec := search.IndexSpec{
		Model:          model,
		MappingVersion: search.MappingVersion,
		Primaries:      1,
		RoutingShards:  24,
		Replicas:       0,
	}
	if err := adapter.EnsureIndex(
		integration.WithTestOperation(t, t.Context()),
		index,
		spec,
	); err != nil {
		t.Fatalf("create search index: %v", err)
	}
	if err := adapter.SetAlias(
		integration.WithTestOperation(t, t.Context()),
		search.PublicAlias,
		index,
	); err != nil {
		t.Fatalf("set public alias: %v", err)
	}
	if err := stores.InitializeSearchIndex(
		integration.WithTestOperation(t, t.Context()),
		index,
	); err != nil {
		t.Fatalf("record serving search index: %v", err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.DatagenAllowTarget, cfg.AuditKafkaBrokers, cfg.AuditWriterDSN, cfg.AuditAllowUnrecorded = "local", "", cfg.DatabaseURL, false
	return cfg
}

func runCohortCommand(t *testing.T, cfg *config.Config, seed int64, flags ...string) ([]byte, error) {
	t.Helper()
	return runDatagenSearchCommand(
		t,
		cfg,
		append([]string{"--verify-cohort", "--seed", strconv.FormatInt(seed, 10)}, flags...)...,
	)
}

func runDatagenSearchCommand(t *testing.T, cfg *config.Config, flags ...string) ([]byte, error) {
	t.Helper()
	return runAuditedCommand(
		t,
		cfg,
		append([]string{"ops", "qa", "datagen", "search"}, flags...)...,
	)
}

func clearCohortPrefix(t *testing.T, cluster string, prefix []byte) {
	defer fdbadapter.SetTestPrefix(nil)
	database, err := fdbadapter.Open(cluster, cohortTransactionTimeout)
	if err != nil {
		t.Logf("cleanup: open fdb: %v", err)
		return
	}
	end := append(bytes.Clone(prefix), 0xFF)
	if _, err := database.Transact(func(transaction fdb.Transaction) (any, error) {
		transaction.ClearRange(fdb.KeyRange{
			Begin: fdb.Key(prefix),
			End:   fdb.Key(end),
		})
		return nil, nil
	}); err != nil {
		t.Logf("cleanup: clear range: %v", err)
	}
}
