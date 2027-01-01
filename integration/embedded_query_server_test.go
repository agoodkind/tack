package integration

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	appruntime "goodkind.io/tack/runtime"
)

type queryOptions struct {
	Public        bool
	ResponseBytes int
	Primaries     int
}

func defaultQueryOptions() queryOptions {
	return queryOptions{Public: true, ResponseBytes: 16384, Primaries: 1}
}

type searchOperationKey struct{}

// The recorder assigns an operation ID before authentication. Capture it for
// this call because the audit record omits the client request ID.
func searchRoute(graph *appruntime.Graph) http.Handler {
	return graph.Requests.MCP(
		func(next http.Handler) http.Handler {
			authenticated := graph.AuthMiddleware(next)

			return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				ctx := request.Context()
				if id, ok := ctx.Value(searchOperationKey{}).(*uuid.UUID); ok {
					*id, _ = audit.OpIDFromContext(ctx)
				}

				authenticated.ServeHTTP(writer, request)
			})
		},
		graph.MCPHandler,
	)
}

func configureQueryEnvironment(t *testing.T, options queryOptions) {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("generate cursor key: %v", err)
	}

	t.Setenv("ENV", "production")
	t.Setenv("OPENSEARCH_PUBLIC_ENABLED", strconv.FormatBool(options.Public))
	t.Setenv("OPENSEARCH_CURSOR_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("OPENSEARCH_RESPONSE_MAX_BYTES", strconv.Itoa(options.ResponseBytes))
	t.Setenv("AUTH_MEMBERSHIP_CACHE_LIFETIME", "0s")
	t.Setenv("AUTH_TOKEN_CACHE_LIFETIME", "0s")
}

func queryConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := harnessConfig(t)
	cfg.AuditKafkaBrokers = ""
	cfg.AuditAllowUnrecorded = false
	cfg.AuditReadFlushInterval = 10 * time.Millisecond

	return cfg
}

// buildQueryGraph builds one Tack process over the shared engines.
func buildQueryGraph(t *testing.T, cfg *config.Config) *appruntime.Graph {
	t.Helper()
	graph, err := appruntime.BuildGraph(WithTestOperation(t, t.Context()), cfg)
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	t.Cleanup(graph.Close)
	graph.MCPRoute = searchRoute(graph)

	return graph
}

// processHarness returns a harness for another process with the same token.
func processHarness(harness *MCPHarness, graph *appruntime.Graph) *MCPHarness {
	return &MCPHarness{
		driver:    harness.driver,
		handler:   graph.MCPRoute,
		token:     harness.token,
		ledgerDSN: harness.ledgerDSN,
		orgID:     harness.orgID,
		Workspace: harness.Workspace,
		Project:   "",
		outbox:    harness.outbox,
		titles:    harness.titles,
	}
}
