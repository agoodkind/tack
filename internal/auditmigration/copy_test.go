package auditmigration

import (
	"context"
	"database/sql"
	"errors"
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

func TestStatementBuilders(t *testing.T) {
	t.Parallel()

	users := findHistoricalTable(t, "tack.users")
	events := findHistoricalTable(t, "audit.events")

	for _, table := range []copyTable{users, events} {
		query := table.sourceSelect()
		if !strings.HasPrefix(query, "SELECT ") ||
			!strings.HasSuffix(query, " FROM "+table.source) {
			t.Fatalf("unexpected sourceSelect for %s: %s", table.source, query)
		}

		if strings.Contains(query, "ORDER BY") || strings.Contains(query, "WHERE") ||
			strings.Contains(query, "LIMIT") {
			t.Fatalf("sourceSelect for %s must not sort, filter, or limit: %s", table.source, query)
		}
	}

	wantUsersInsert := "INSERT INTO tack.users " +
		"(`id`, `email`, `display_name`, `avatar_url`, `is_active`, `created_at`, `updated_at`) " +
		"VALUES (UNHEX(?), ?, ?, ?, ?, ?, ?), (UNHEX(?), ?, ?, ?, ?, ?, ?) " +
		"ON DUPLICATE KEY UPDATE `id` = `id`"
	if got := users.targetInsertBatch(2); got != wantUsersInsert {
		t.Fatalf("users targetInsertBatch:\ngot:  %s\nwant: %s", got, wantUsersInsert)
	}

	eventsInsert := events.targetInsertBatch(2)
	if !strings.HasPrefix(eventsInsert, "INSERT INTO audit.events (`org_id`, ") ||
		!strings.HasSuffix(eventsInsert, " ON DUPLICATE KEY UPDATE `org_id` = `org_id`") ||
		strings.Count(eventsInsert, "), (") != 1 {
		t.Fatalf("unexpected events targetInsertBatch: %s", eventsInsert)
	}

	wantUsersVerifySuffix := " FROM tack.users WHERE `id` IN (UNHEX(?), UNHEX(?))"
	if got := users.targetVerifyBatch(2); !strings.HasSuffix(got, wantUsersVerifySuffix) {
		t.Fatalf("users targetVerifyBatch:\ngot:  %s\nwant suffix: %s", got, wantUsersVerifySuffix)
	}

	wantEventsVerifySuffix := " FROM audit.events WHERE (`org_id`, `shard`, `event_time`, `seq`, `event_id`) " +
		"IN ((UNHEX(?), ?, ?, ?, UNHEX(?)), (UNHEX(?), ?, ?, ?, UNHEX(?)))"
	if got := events.targetVerifyBatch(2); !strings.HasSuffix(got, wantEventsVerifySuffix) {
		t.Fatalf(
			"events targetVerifyBatch:\ngot:  %s\nwant suffix: %s",
			got,
			wantEventsVerifySuffix,
		)
	}
}

func TestRowKeyAndVerifyPageRows(t *testing.T) {
	t.Parallel()

	nullField := sql.NullString{String: "", Valid: false}
	emptyField := sql.NullString{String: "", Valid: true}
	if rowKey([]sql.NullString{nullField}) == rowKey([]sql.NullString{emptyField}) {
		t.Fatal("rowKey collided NULL with empty string")
	}

	firstSplit := rowKey([]sql.NullString{{String: "ab", Valid: true}, {String: "c", Valid: true}})
	secondSplit := rowKey([]sql.NullString{{String: "a", Valid: true}, {String: "bc", Valid: true}})
	if firstSplit == secondSplit {
		t.Fatal("rowKey collided different column boundaries")
	}

	users := findHistoricalTable(t, "tack.users")
	sourceRow := []sql.NullString{
		{String: "00112233445566778899aabbccddeeff", Valid: true},
		{String: "alice@example.com", Valid: true},
		nullField,
		nullField,
		{String: "1", Valid: true},
		{String: "2026-01-01 00:00:00.000000", Valid: true},
		{String: "2026-01-01 00:00:00.000000", Valid: true},
	}
	matching := map[string][]sql.NullString{rowKey(sourceRow[:1]): sourceRow}
	requireCopySuccess(
		t,
		verifyPageRows(t.Context(), users, [][]sql.NullString{sourceRow}, matching),
	)

	missingErr := verifyPageRows(
		t.Context(),
		users,
		[][]sql.NullString{sourceRow},
		map[string][]sql.NullString{},
	)
	if !errors.Is(missingErr, errCopyConflict) ||
		!strings.Contains(missingErr.Error(), "matches another row's unique key") {
		t.Fatalf("missing target row error = %v", missingErr)
	}

	changedEmail := append([]sql.NullString(nil), sourceRow...)
	changedEmail[1] = sql.NullString{String: "bob@example.com", Valid: true}
	emailErr := verifyPageRows(
		t.Context(),
		users,
		[][]sql.NullString{sourceRow},
		map[string][]sql.NullString{rowKey(sourceRow[:1]): changedEmail},
	)
	if !errors.Is(emailErr, errCopyConflict) ||
		!strings.Contains(emailErr.Error(), "in column email") {
		t.Fatalf("changed email error = %v", emailErr)
	}

	emptyDisplayName := append([]sql.NullString(nil), sourceRow...)
	emptyDisplayName[2] = emptyField
	nullErr := verifyPageRows(
		t.Context(),
		users,
		[][]sql.NullString{sourceRow},
		map[string][]sql.NullString{rowKey(sourceRow[:1]): emptyDisplayName},
	)
	if !errors.Is(nullErr, errCopyConflict) ||
		!strings.Contains(nullErr.Error(), "in column display_name") {
		t.Fatalf("null versus empty display_name error = %v", nullErr)
	}
}

func findHistoricalTable(t *testing.T, target string) copyTable {
	t.Helper()

	for _, table := range historicalTables() {
		if table.target == target {
			return table
		}
	}

	t.Fatalf("historicalTables omitted %s", target)

	return copyTable{}
}
