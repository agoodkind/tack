//go:build runtimeaudit

package integration_test

import (
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// toolCall invokes an MCP tool with a unique request ID and returns audit
// evidence and the tool's text result.
func (env *coverageEnv) toolCall(
	t *testing.T,
	tool string,
	arguments map[string]any,
) (coverageEvidence, string) {
	t.Helper()
	requestID := newRequestID(t, "coverage-"+tool)
	response := env.server.rpc(
		t,
		requestID,
		"tools/call",
		map[string]any{"name": tool, "arguments": arguments},
	)
	evidence := coverageEvidence{
		orgID:     env.server.orgID,
		requestID: requestID,
		actorID:   uuid.Nil,
		outcome:   "",
		outbox:    nil,
		body:      response.body,
		targetID:  argumentNodeID(t, arguments),
	}
	return evidence, toolText(t, response)
}

// toolCase creates a tool invocation case with an expected audit verb and
// outcome. It derives arguments from the test environment.
func toolCase(
	tool string,
	verb audit.Verb,
	outcome audit.Outcome,
	arguments func(t *testing.T, env *coverageEnv) map[string]any,
) coverageCase {
	return coverageCase{
		run: func(t *testing.T, env *coverageEnv) coverageEvidence {
			evidence, _ := env.toolCall(t, tool, arguments(t, env))
			return evidence
		},
		verb:    verb,
		outcome: outcome,
		check:   nil,
	}
}
