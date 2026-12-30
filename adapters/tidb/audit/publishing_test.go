package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

func TestTiDBRelaysSerializeAcknowledgmentsWithPublisherGrants(t *testing.T) {
	dsn := os.Getenv("TACK_TIDB_TEST_DSN")
	if dsn == "" || testing.Short() {
		t.Skip("set TACK_TIDB_TEST_DSN to a disposable TiDB database with Tack migrations")
	}

	admin, err := sql.Open("mysql", dsn)
	requireTiDBSuccess(t, err)
	t.Cleanup(func() { requireTiDBSuccess(t, admin.Close()) })
	publisher := testTiDBPublisher(t, admin, dsn)

	ctx := t.Context()
	organizationID := uuid.New()
	first := tiDBTestEvent(organizationID)
	second := first
	second.EventID = tiDBSameShardID(first)

	requireTiDBSuccess(t, WriteTiDBEvent(ctx, admin, first))
	requireTiDBSuccess(t, WriteTiDBEvent(ctx, admin, second))
	t.Cleanup(func() {
		_, err := admin.ExecContext(
			context.Background(),
			"DELETE FROM audit.pending_events WHERE event_id IN (?, ?)",
			first.EventID[:],
			second.EventID[:],
		)
		requireTiDBSuccess(t, err)
	})

	outbox := tiDBRelayOutbox{pool: publisher}
	group := TiDBOutboxGroup(organizationID, coreaudit.ShardOf(first.Actor.ID, first.EventID))
	refused := errors.New("fixture producer stopped before acknowledgment")
	count, _, err := outbox.Claim(
		ctx,
		group,
		2,
		func(context.Context, coreaudit.PendingEvent) error {
			return refused
		},
	)
	if count != 0 || !errors.Is(err, refused) {
		t.Fatalf("refused produce = %d, %v, want 0 and a producer refusal", count, err)
	}

	var firstPending, secondPending uuid.UUID
	requireTiDBSuccess(
		t,
		admin.QueryRowContext(
			ctx,
			`
		SELECT event_id FROM audit.pending_events WHERE group_id = ? ORDER BY created_at, event_id LIMIT 1
	`,
			group,
		).Scan(
			&firstPending,
		),
	)
	requireTiDBSuccess(
		t,
		admin.QueryRowContext(
			ctx,
			`
		SELECT event_id FROM audit.pending_events WHERE group_id = ? ORDER BY created_at DESC, event_id DESC LIMIT 1
	`,
			group,
		).Scan(
			&secondPending,
		),
	)
	if firstPending == secondPending {
		t.Fatal("refused produce deleted a pending TiDB event")
	}

	var workers sync.WaitGroup
	published := make(chan uuid.UUID, 2)
	errs := make(chan error, 2)

	for range 2 {
		workers.Go(func() {
			count, _, err := outbox.Claim(
				ctx,
				group,
				1,
				func(_ context.Context, row coreaudit.PendingEvent) error {
					published <- row.Event.EventID

					return nil
				},
			)
			if err != nil {
				errs <- err

				return
			}

			if count != 1 {
				errs <- fmt.Errorf("relay published %d rows, want 1", count)
			}
		})
	}

	workers.Wait()
	close(errs)
	close(published)

	for err := range errs {
		t.Fatal(err)
	}

	if len(published) != 2 {
		t.Fatalf("concurrent TiDB relays acknowledged %d events, want 2", len(published))
	}

	if gotFirst, gotSecond := <-published, <-published; gotFirst != firstPending ||
		gotSecond != secondPending {
		t.Fatalf(
			"TiDB relays acknowledged %s and %s, want %s and %s",
			gotFirst,
			gotSecond,
			firstPending,
			secondPending,
		)
	}

	requireTiDBSuccess(
		t,
		admin.QueryRowContext(
			ctx,
			"SELECT COUNT(*) FROM audit.pending_events WHERE event_id IN (?, ?)",
			first.EventID[:],
			second.EventID[:],
		).Scan(
			&count,
		),
	)
	if count != 0 {
		t.Fatalf("TiDB retained %d acknowledged audit events", count)
	}
}

func testTiDBPublisher(t *testing.T, admin *sql.DB, dsn string) *sql.DB {
	t.Helper()
	ctx := t.Context()
	config, err := mysql.ParseDSN(dsn)
	requireTiDBSuccess(t, err)
	config.User = "test_relay_" + uuid.NewString()[:8]
	config.Passwd = uuid.NewString()
	identity := fmt.Sprintf("'%s'@'%%'", config.User)
	query := fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, config.Passwd)
	_, err = admin.ExecContext(ctx, query)
	requireTiDBSuccess(t, err)
	t.Cleanup(func() {
		_, err := admin.ExecContext(context.Background(), "DROP USER "+identity)
		requireTiDBSuccess(t, err)
	})
	_, err = admin.ExecContext(ctx, "GRANT 'tack_audit_publisher' TO "+identity)
	requireTiDBSuccess(t, err)
	_, err = admin.ExecContext(ctx, "SET DEFAULT ROLE 'tack_audit_publisher' TO "+identity)
	requireTiDBSuccess(t, err)

	pool, err := sql.Open("mysql", config.FormatDSN())
	requireTiDBSuccess(t, err)
	t.Cleanup(func() { requireTiDBSuccess(t, pool.Close()) })

	return pool
}
