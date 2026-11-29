package auditmigration

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/testenv"
)

func TestMain(main *testing.M) {
	main.Run()
	_ = testenv.Release(context.Background())
}

func TestCopyPreservesHistoryAndRefusesConflictingRetries(t *testing.T) {
	dsn := os.Getenv("TACK_TIDB_COPY_TEST_DSN")
	if dsn == "" || testing.Short() {
		t.Skip(
			"set TACK_TIDB_COPY_TEST_DSN to an empty disposable TiDB database with Tack migrations",
		)
	}

	ctx := t.Context()
	sourceDSN := testenv.Ledger(t)
	source, err := pgxpool.New(ctx, sourceDSN)
	requireCopySuccess(t, err)
	t.Cleanup(source.Close)
	target, err := sql.Open("mysql", dsn)
	requireCopySuccess(t, err)
	t.Cleanup(func() { requireCopySuccess(t, target.Close()) })

	organizationID, eventID := writeCopyFixture(t, ctx, sourceDSN)
	t.Cleanup(func() {
		cleanup := context.Background()

		for _, table := range []string{
			"audit.events",
			"audit.chain_heads",
			"audit.event_parts",
			"audit.pii",
		} {
			_, err := target.ExecContext(
				cleanup,
				"DELETE FROM "+table+" WHERE org_id = ?",
				organizationID[:],
			)
			requireCopySuccess(t, err)
		}

		_, err := target.ExecContext(
			cleanup,
			"DELETE FROM audit.projected_events WHERE event_id = ?",
			eventID[:],
		)
		requireCopySuccess(t, err)
	})

	const fixtureDigest = "fixture-digest"
	_, err = source.Exec(
		ctx,
		`
		INSERT INTO audit.event_parts (org_id, event_id, part_index, digest, payload)
		VALUES ($1, $2, 0, $3, $4)
	`,
		organizationID,
		eventID,
		fixtureDigest,
		[]byte{0, 0xFF, 0x10},
	)
	requireCopySuccess(t, err)

	accountCount := copyPageSize + 1
	_, err = source.Exec(
		ctx,
		"INSERT INTO users (email) SELECT 'copy-fixture-' || number FROM generate_series(1, $1) AS number",
		accountCount,
	)
	requireCopySuccess(t, err)
	t.Cleanup(func() {
		_, err := target.ExecContext(
			context.Background(),
			"DELETE FROM tack.users WHERE email LIKE 'copy-fixture-%'",
		)
		requireCopySuccess(t, err)
	})

	preview, err := Copy(ctx, source, target, false)
	requireCopySuccess(t, err)
	assertCopyCount(t, preview, "audit.events", 1, 0)
	first, err := Copy(ctx, source, target, true)
	requireCopySuccess(t, err)
	assertCopyCount(t, first, "audit.events", 1, 1)
	assertCopyCount(t, first, "audit.event_parts", 1, 1)
	assertCopyCount(t, first, "tack.users", int64(accountCount), int64(accountCount))
	retry, err := Copy(ctx, source, target, true)
	requireCopySuccess(t, err)
	assertCopyCount(t, retry, "audit.events", 1, 1)

	_, err = target.ExecContext(
		ctx,
		"UPDATE audit.events SET idempotency_key = ? WHERE event_id = ?",
		"target changed",
		eventID[:],
	)
	requireCopySuccess(t, err)
	_, err = Copy(ctx, source, target, true)
	if err == nil ||
		!strings.Contains(err.Error(), "differs from the source in column idempotency_key") {
		t.Fatalf("retry with different target history: %v", err)
	}
}

func writeCopyFixture(t *testing.T, ctx context.Context, dsn string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	recorder, err := audit.NewYBRecorder(ctx, dsn)
	requireCopySuccess(t, err)
	defer recorder.Close()
	var event audit.Event
	event.EventID = uuid.New()
	event.Actor.Type = audit.ActorUser
	event.Actor.ID = uuid.New()
	event.Context.OrgID = uuid.New()
	event.Context.Source = audit.SourceMCP
	event.Entity.Type = "node"
	event.Entity.ID = uuid.New()
	event.Verb = string(audit.VerbNodeRead)
	event.OccurredAt = clock.Now().UTC().Truncate(time.Microsecond)
	requireCopySuccess(t, recorder.Record(ctx, event))

	return event.Context.OrgID, event.EventID
}

func assertCopyCount(t *testing.T, report []TableCopy, table string, source, target int64) {
	t.Helper()

	for _, row := range report {
		if row.Table == table {
			if row.Source != source || row.Target != target {
				t.Fatalf(
					"%s copied source %d target %d, want %d and %d",
					table,
					row.Source,
					row.Target,
					source,
					target,
				)
			}

			return
		}
	}

	t.Fatalf("copy result omitted %s", table)
}

func requireCopySuccess(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
