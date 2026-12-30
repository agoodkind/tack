package integration_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/go-sql-driver/mysql"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
)

const (
	// organizationUnavailableResponse is the body of the HTTP 503 response for
	// a failed organization lookup.
	organizationUnavailableResponse = `{"error":"organization unavailable"}`
	// hideMembershipsStatement renames the membership table. Membership reads
	// then fail with a database error.
	hideMembershipsStatement = "RENAME TABLE tack.org_members TO tack.org_members_lookup_test"
	// restoreMembershipsStatement restores the membership table name.
	restoreMembershipsStatement = "RENAME TABLE tack.org_members_lookup_test TO tack.org_members"
	// mysqlTableNotFoundError is the MySQL/TiDB server code when a table does not exist.
	mysqlTableNotFoundError = 1146
)

// hideLedgerTable runs the hide statement on TiDB and returns a function that
// runs the restore statement. Cleanup also runs the restore statement unless
// that function succeeded.
func hideLedgerTable(t *testing.T, hide, restore string) func() {
	t.Helper()
	admin := tidbtest.Engine.TiDBPool(t, tidbtest.Engine.TiDB(t))
	hidden := true
	t.Cleanup(func() {
		if !hidden {
			return
		}

		if _, err := admin.ExecContext(context.WithoutCancel(t.Context()), restore); err != nil {
			var mysqlErr *mysql.MySQLError
			if errors.As(err, &mysqlErr) && mysqlErr.Number == mysqlTableNotFoundError {
				return
			}

			t.Errorf("run %q: %v", restore, err)
		}
	})
	if _, err := admin.ExecContext(t.Context(), hide); err != nil {
		t.Fatalf("run %q: %v", hide, err)
	}

	return func() {
		t.Helper()
		if _, err := admin.ExecContext(t.Context(), restore); err != nil {
			t.Fatalf("run %q: %v", restore, err)
		}

		hidden = false
	}
}

// TestRuntimeAuditOrganizationLookupFailure builds a public server that does
// not cache memberships. It sends one ping, which stores the caller's token in
// the token cache. It then renames the membership table and calls
// tack_list_workspaces, and the organization lookup fails with a database
// error. The server must answer HTTP 503 with the organization unavailable
// body. The ledger must contain one failed workspace.list event in the system
// organization for the verified user with the organization_unavailable code.
func TestRuntimeAuditOrganizationLookupFailure(t *testing.T) {
	cfg := publicConfig(t)
	cfg.AuthMembershipCacheLifetime = 0
	server := newPublicServer(t, cfg, nil)
	if warm := server.rpc(
		t,
		newRequestID(t, "lookup-warm"),
		"ping",
		map[string]any{},
	); warm.status != http.StatusOK {
		t.Fatalf("ping status = %d, want 200: %s", warm.status, warm.body)
	}

	restoreMemberships := hideLedgerTable(t, hideMembershipsStatement, restoreMembershipsStatement)
	requestID := newRequestID(t, "lookup-failure")
	response := server.rpc(
		t,
		requestID,
		"tools/call",
		map[string]any{"name": "tack_list_workspaces", "arguments": map[string]any{}},
	)
	restoreMemberships()
	if response.status != http.StatusServiceUnavailable ||
		string(response.body) != organizationUnavailableResponse {
		t.Fatalf(
			"response = %d %s, want 503 %s",
			response.status,
			response.body,
			organizationUnavailableResponse,
		)
	}

	ledger := startPublicLedger(t, server)
	row := ledger.row(t, audit.SystemOrgID(), requestID)
	requireReadRow(t, row, audit.VerbWorkspaceList, audit.OutcomeAttempted, "", response.body)
	if row.ActorID != server.userID || row.Context.Tool != "tack_list_workspaces" {
		t.Fatalf(
			"event %s actor = %s, tool = %q, want the verified user %s and tack_list_workspaces",
			row.EventID,
			row.ActorID,
			row.Context.Tool,
			server.userID,
		)
	}
}
