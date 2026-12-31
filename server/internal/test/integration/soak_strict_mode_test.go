package integration_test

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"

	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/ops/cli"
	"goodkind.io/tack/server/internal/test/integration"
	"goodkind.io/tack/testenv"
)

const (
	// strictSoakKinds is the number of operation kinds in the soak mix.
	strictSoakKinds      = 15
	strictSoakOperations = 3 * strictSoakKinds
)

// TestNodeIntegrityStrictDatagenSoakAfterActivation verifies that all
// 45 soak operations succeed with strict validation active. The soak stops
// at its first failed operation. The max_ops stop reason with 45 operations
// means that every operation succeeded.
func TestNodeIntegrityStrictDatagenSoakAfterActivation(t *testing.T) {
	integration.SetupTestEnv(t)
	activateStrict(t)

	result := runStrictSoak(t)
	if result.StopReason != "max_ops" || result.Operations != strictSoakOperations {
		t.Fatalf(
			"soak after activation stopped with %q after %d operations, want max_ops after %d",
			result.StopReason,
			result.Operations,
			strictSoakOperations,
		)
	}
}

type strictSoakResult struct {
	StopReason string `json:"stop_reason"`
	Operations int    `json:"operations"`
}

// runStrictSoak turns public search off. With public search off, the soak
// counts each search operation as unavailable and does not fail it.
func runStrictSoak(t *testing.T) strictSoakResult {
	t.Helper()
	ledgerDSN := tidbtest.Engine.TiDB(t)
	t.Setenv("DATABASE_URL", ledgerDSN)
	t.Setenv("FDB_CLUSTER_FILE", testenv.FoundationDB(t))
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cfg.DatagenAllowTarget = "local"
	cfg.AuditKafkaBrokers = ""
	cfg.AuditAllowUnrecorded = true
	cfg.SearchPublicEnabled = false
	pool := tidbtest.Engine.TiDBPool(t, ledgerDSN)
	output := &bytes.Buffer{}
	factory := cli.System(cfg)
	factory.Out = output
	factory.SetAuditOutbox(tidbaudit.NewTiDBOutbox(pool))
	t.Cleanup(factory.CloseAuditOutbox)
	root := nodeAuditCommandRoot(factory)
	root.SetArgs([]string{
		"--execute",
		"--output",
		"json",
		"--operator-id",
		"019dd226-440e-729a-a442-281aaf73ca34",
		"--operator-email",
		"operator@example.com",
		"--operator-name",
		"Strict Soak Test",
		"ops",
		"qa",
		"datagen",
		"soak",
		"--commit",
		"--duration",
		"10m",
		"--rate",
		"1000",
		"--max-ops",
		strconv.Itoa(strictSoakOperations),
		"--seed",
		strconv.FormatInt(clock.Now().UnixNano(), 10),
	})
	if err := root.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("ops qa datagen soak --commit after activation: %v\n%s", err, output.String())
	}

	var decoded struct {
		Result strictSoakResult `json:"result"`
	}
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil {
		t.Fatalf("decode the soak output %q: %v", output.String(), err)
	}

	return decoded.Result
}
