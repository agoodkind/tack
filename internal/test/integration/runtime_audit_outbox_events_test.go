package integration_test

import (
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/audit"
)

// readOutboxEvents returns the audit.pending_events events of verb by actor in
// creation order.
func readOutboxEvents(
	t *testing.T,
	pool *sql.DB,
	verb audit.Verb,
	actor uuid.UUID,
) []audit.Event {
	t.Helper()

	return outboxEventsByQuery(
		t,
		pool,
		"runtime_audit_verb_outbox.sql",
		string(verb),
		actor.String(),
	)
}
