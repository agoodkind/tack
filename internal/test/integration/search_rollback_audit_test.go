package integration_test

import (
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
)

func requireRollbackAudit(
	t *testing.T,
	fixture rolloutFixture,
	operatorID uuid.UUID,
	authorityID uuid.UUID,
) {
	t.Helper()
	pool := tidbtest.Engine.TiDBPool(t, fixture.cfg.DatabaseURL)
	events := outboxEventsByQuery(
		t,
		pool,
		"runtime_audit_verb_outbox.sql",
		string(audit.VerbOpsSearchAccessRollback),
		operatorID.String(),
	)
	attempts := eventsInPhase(events, audit.PhaseAttempt, uuid.Nil)
	if len(attempts) != 1 || attempts[0].Context.Target == nil ||
		attempts[0].Context.Target.Reference != searchdomain.AccessRolloutTargetReference(
			authorityID.String(),
		) {
		t.Fatalf("rollback command attempts for authority %s = %+v", authorityID, attempts)
	}

	for _, event := range events {
		if event.Context.Phase != audit.PhaseAttempt || event.Outcome != audit.OutcomeAttempted {
			t.Fatalf("rollback command recorded an execution result: %+v", event)
		}
	}
}
