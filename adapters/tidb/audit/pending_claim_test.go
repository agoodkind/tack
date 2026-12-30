package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

func TestTiDBPendingClaimResumesAfterSelectedGroup(t *testing.T) {
	dsn := os.Getenv("TACK_TIDB_TEST_DSN")
	if dsn == "" || testing.Short() {
		t.Skip("set TACK_TIDB_TEST_DSN to a disposable TiDB database with Tack migrations")
	}

	pool, err := sql.Open("mysql", dsn)
	requireTiDBSuccess(t, err)
	t.Cleanup(func() { requireTiDBSuccess(t, pool.Close()) })

	const lowerGroup int16 = 5
	const upperGroup int16 = 10

	ctx := t.Context()
	organizationID := uuid.New()
	eventGroups := make(map[uuid.UUID]int16)

	for _, group := range []int16{upperGroup, upperGroup, lowerGroup} {
		event := tiDBTestEvent(organizationID)
		eventGroups[event.EventID] = group
		payload, err := json.Marshal(event)
		requireTiDBSuccess(t, err)
		_, err = pool.ExecContext(ctx, insertTiDBEvent, group, event.EventID[:], payload)
		requireTiDBSuccess(t, err)
		t.Cleanup(func() {
			_, err := pool.ExecContext(
				context.Background(),
				"DELETE FROM audit.pending_events WHERE event_id = ?",
				event.EventID[:],
			)
			requireTiDBSuccess(t, err)
		})
	}

	outbox := tiDBRelayOutbox{pool: pool}
	const initialGroup int16 = 8
	start := initialGroup

	for _, want := range []int16{upperGroup, lowerGroup, upperGroup} {
		var publishedGroup int16
		count, next, err := outbox.Claim(
			ctx,
			start,
			1,
			func(_ context.Context, pending coreaudit.PendingEvent) error {
				publishedGroup = eventGroups[pending.Event.EventID]

				return nil
			},
		)
		requireTiDBSuccess(t, err)
		if count != 1 || publishedGroup != want {
			t.Fatalf(
				"claim from group %d published %d events from group %d, want one from group %d",
				start,
				count,
				publishedGroup,
				want,
			)
		}

		start = next
	}
}
