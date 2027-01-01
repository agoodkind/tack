//go:build runtimeaudit

package integration_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
)

func addSearchCase(cases map[string]coverageCase) {
	cases["mcp tool tack_search"] = coverageCase{
		run:     runSearchCase,
		verb:    audit.VerbNodeSearch,
		outcome: audit.OutcomeAttempted,
		check:   requireSearchAttempt,
	}
}

// The fixture makes one search as this user. Tack omits request IDs from
// access attempts and does not audit internal search session writes.
func requireSearchAttempt(t *testing.T, _ *coverageEnv, rows []audit.Row) {
	t.Helper()
	count := 0
	for _, row := range rows {
		if row.Action != string(audit.VerbNodeSearch) || row.Outcome != audit.OutcomeAttempted {
			continue
		}
		requireReadRow(t, row, audit.VerbNodeSearch, audit.OutcomeAttempted, "", nil)
		if row.Context.RequestID != "" {
			t.Fatal("search attempt retained the client request ID")
		}
		count++
	}
	if count != 1 {
		t.Fatalf("got %d search attempts, want one", count)
	}
}

// runSearchCase invokes tack_search and validates its tool result. It expects
// success with OpenSearch and an error result without OpenSearch.
func runSearchCase(t *testing.T, env *coverageEnv) coverageEvidence {
	t.Helper()
	requestID := newRequestID(t, "coverage-search")
	response := env.server.rpc(
		t,
		requestID,
		"tools/call",
		map[string]any{
			"name": "tack_search",
			"arguments": map[string]any{
				"workspace_reference": env.server.workspace,
				"query":               "coverage",
			},
		},
	)
	evidence := coverageEvidence{
		orgID:     env.server.orgID,
		requestID: "",
		actorID:   env.server.userID,
		outcome:   "",
		outbox:    nil,
		body:      response.body,
		targetID:  uuid.Nil,
	}
	if env.searchEnabled {
		toolText(t, response)
		return evidence
	}
	if response.status != http.StatusOK ||
		!strings.Contains(string(response.body), `"isError":true`) {
		t.Fatalf(
			"tack_search did not return the expected HTTP 200 response with isError=true while OpenSearch was disabled; the observed status and body follow: %d %s",
			response.status,
			response.body,
		)
	}
	return evidence
}
