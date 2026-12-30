package integration_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
	auditadapter "goodkind.io/tack/internal/audit"
	"goodkind.io/tack/testenv"
)

// auditUnavailableResponse is the body of the HTTP 503 response for a refused
// audit event.
const auditUnavailableResponse = `{"error":"audit recording unavailable"}`

type tiDBOutboxRecorder struct {
	outbox *auditadapter.TiDBOutbox
}

func (recorder tiDBOutboxRecorder) Record(ctx context.Context, event audit.Event) error {
	return recorder.outbox.WriteOutbox(ctx, event)
}

// TestRuntimeAuditTokenUseRefusedWhenRecordingFails authenticates with a real
// API token when the auth middleware writes auth.token_used through a TiDB
// login that lacks privileges on audit.pending_events. The request must
// receive HTTP 503 with the audit unavailable body, and the ledger must not
// contain an auth.token_used row for the request. A subsequent request through
// the production server must succeed and store its auth.token_used row in the
// TiDB ledger.
func TestRuntimeAuditTokenUseRefusedWhenRecordingFails(t *testing.T) {
	stack := startRuntimeAuditStack(t)

	t.Setenv("ENV", "production")

	cfg := publicConfig(t)
	tidbDSN := tidbtest.Engine.TiDB(t)
	cfg.AuditKafkaBrokers, cfg.AuditKafkaTopic = testenv.Kafka(t), stack.topic
	cfg.AuditAllowUnrecorded = false
	server := buildPublicServer(t, cfg, nil)

	bareDSN := createTiDBUserDSN(t, stack.admin, tidbDSN, "tack_test_bare_", nil)
	barePool := tidbtest.Engine.TiDBPool(t, bareDSN)
	refusingAuth := auth.Bearer(
		tidb.NewTokenRepo(stack.admin),
		tidb.NewOrgMemberRepo(stack.admin),
		audit.CanonicalRecorder{
			Inner: tiDBOutboxRecorder{outbox: auditadapter.NewTiDBOutbox(barePool)},
		},
	)
	refusingHandler := telemetry.RequestLogger(
		server.graph.Requests.MCP(refusingAuth, server.graph.MCPHandler),
	)

	refusedID := newRequestID(t, "token-use-refused")
	body := rpcBody(t, "tools/list", map[string]any{})
	request := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/mcp",
		bytes.NewReader(body),
	)
	request.Header.Set(telemetry.RequestIDHeader, refusedID)
	request.Header.Set("Authorization", "Bearer "+server.token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	refused := httptest.NewRecorder()
	refusingHandler.ServeHTTP(refused, request)

	if refused.Code != http.StatusServiceUnavailable ||
		refused.Body.String() != auditUnavailableResponse {
		t.Fatalf(
			"response = %d %s, want 503 %s",
			refused.Code,
			refused.Body.String(),
			auditUnavailableResponse,
		)
	}

	requireNoLedgerTokenUsed(t, stack.reader, server.orgID, refusedID)

	recoveredID := newRequestID(t, "token-use-recovered")
	response := server.rpc(t, recoveredID, "tools/list", map[string]any{})
	if response.status != http.StatusOK {
		t.Fatalf(
			"tools/list status with production recording = %d, want 200: %s",
			response.status,
			response.body,
		)
	}

	ledger := startPublicLedgerOn(t, server, stack)
	rows := ledger.requestRows(t, server.orgID, recoveredID, hasAuthAndOther)
	row := requireTokenUsedRow(t, rows, server.userID)

	requireTokenUsedRowFields(t, row, server.userID, fixtureTokenID(t, server), recoveredID)
}
