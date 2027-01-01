//go:build runtimeaudit

package integration_test

import (
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

func (env *topLevelEnv) requireCommandEvent(
	t *testing.T,
	operatorID uuid.UUID,
	command topLevelCase,
) {
	t.Helper()

	events := fdbOutboxVerbEvents(t, env.cluster, command.verb, operatorID)
	for _, event := range events {
		if event.Outcome != command.outcome {
			continue
		}

		if command.finalRead && (event.Context.OperationClass != audit.OperationRead ||
			event.Context.Phase != audit.PhaseAttempt) {
			continue
		}

		return
	}

	t.Fatalf(
		"FoundationDB did not record %s for operator %s with outcome %s",
		command.verb,
		operatorID,
		command.outcome,
	)
}
