package auditmigration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestWriteTargetPageWithRetry(t *testing.T) {
	t.Parallel()

	users := findHistoricalTable(t, "tack.users")
	rowAlice := testUserCopyRow("00112233445566778899aabbccddeeff", "alice@example.com")
	rowBob := testUserCopyRow("ffeeddccbbaa99887766554433221100", "bob@example.com")
	page := [][]sql.NullString{rowAlice, rowBob}

	t.Run(
		"retries transient error and succeeds",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTargetPageState{
				table:             users,
				stored:            map[string][]sql.NullString{},
				failExecRemaining: maxPageAttempts - 1,
			}
			err := writeTargetPageWithRetry(
				t.Context(),
				openStubTargetPageDB(t, state),
				users,
				page,
			)
			requireCopySuccess(t, err)

			if state.execCount != maxPageAttempts {
				t.Fatalf("execCount = %d, want %d", state.execCount, maxPageAttempts)
			}

			if state.transientFailures != maxPageAttempts-1 {
				t.Fatalf(
					"transientFailures = %d, want %d",
					state.transientFailures,
					maxPageAttempts-1,
				)
			}

			if len(state.stored) != 2 || !state.committed {
				t.Fatalf(
					"stored = %d committed = %t, want 2 and true",
					len(state.stored),
					state.committed,
				)
			}
		},
	)

	t.Run(
		"fails immediately on conflict without retrying",
		func(t *testing.T) {
			t.Parallel()

			alteredBob := append([]sql.NullString(nil), rowBob...)
			alteredBob[1] = sql.NullString{String: "other@example.com", Valid: true}
			state := &stubTargetPageState{
				table: users,
				stored: map[string][]sql.NullString{
					rowKey(rowAlice[:1]): rowAlice,
					rowKey(rowBob[:1]):   alteredBob,
				},
			}
			err := writeTargetPageWithRetry(
				t.Context(),
				openStubTargetPageDB(t, state),
				users,
				page,
			)
			if !errors.Is(err, errCopyConflict) ||
				!strings.Contains(err.Error(), "in column email") {
				t.Fatalf("err = %v, want conflict in column email", err)
			}

			if state.queryCount != 1 || state.execCount != 0 {
				t.Fatalf(
					"queryCount=%d execCount=%d, want 1 and 0 on attempt 1",
					state.queryCount,
					state.execCount,
				)
			}
		},
	)

	t.Run(
		"returns error after exhausting maxPageAttempts",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTargetPageState{
				table:             users,
				stored:            map[string][]sql.NullString{},
				failExecRemaining: maxPageAttempts + 1,
			}
			err := writeTargetPageWithRetry(
				t.Context(),
				openStubTargetPageDB(t, state),
				users,
				page,
			)
			if !errors.Is(err, errCopyStorage) {
				t.Fatalf("err = %v, want errCopyStorage", err)
			}

			if state.execCount != maxPageAttempts {
				t.Fatalf("execCount = %d, want %d", state.execCount, maxPageAttempts)
			}
		},
	)

	t.Run(
		"stops retrying when context is canceled during backoff",
		func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			state := &stubTargetPageState{
				table:             users,
				stored:            map[string][]sql.NullString{},
				failExecRemaining: maxPageAttempts,
			}
			go func() {
				time.Sleep(20 * time.Millisecond)
				cancel()
			}()

			err := writeTargetPageWithRetry(ctx, openStubTargetPageDB(t, state), users, page)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}

			if state.execCount != 1 {
				t.Fatalf("execCount = %d, want 1", state.execCount)
			}
		},
	)
}

func TestCopyPagesPipelined(t *testing.T) {
	t.Parallel()

	users := findHistoricalTable(t, "tack.users")

	t.Run(
		"copies multiple pages concurrently and retries transient failure",
		func(t *testing.T) {
			t.Parallel()

			const pageCount = 12
			const rowsPerPage = 2
			pages := make([][][]sql.NullString, 0, pageCount)

			for pageIndex := range pageCount {
				page := make([][]sql.NullString, 0, rowsPerPage)
				for rowIndex := range rowsPerPage {
					ordinal := pageIndex*rowsPerPage + rowIndex + 1
					idHex := fmt.Sprintf("%032x", ordinal)
					email := fmt.Sprintf("user-%03d@example.com", ordinal)
					page = append(page, testUserCopyRow(idHex, email))
				}

				pages = append(pages, page)
			}

			source := &stubCursorTx{pages: pages}
			state := &stubTargetPageState{
				table:             users,
				stored:            map[string][]sql.NullString{},
				failExecRemaining: 1,
				execDelay:         15 * time.Millisecond,
			}

			copiedRows, err := copyPages(t.Context(), source, openStubTargetPageDB(t, state), users)
			requireCopySuccess(t, err)

			wantRows := int64(pageCount * rowsPerPage)
			if copiedRows != wantRows {
				t.Fatalf("copiedRows = %d, want %d", copiedRows, wantRows)
			}

			if !source.declared || !source.closed {
				t.Fatalf(
					"declared=%t closed=%t, want true and true",
					source.declared,
					source.closed,
				)
			}

			if int64(len(state.stored)) != wantRows {
				t.Fatalf("stored = %d, want %d", len(state.stored), wantRows)
			}

			if state.maxConcurrentExecs < 2 {
				t.Fatalf(
					"maxConcurrentExecs = %d, want at least 2 concurrent page workers",
					state.maxConcurrentExecs,
				)
			}

			if state.transientFailures != 1 {
				t.Fatalf("transientFailures = %d, want 1", state.transientFailures)
			}
		},
	)

	t.Run(
		"cancels workers on conflict error without retrying conflict",
		func(t *testing.T) {
			t.Parallel()

			conflictRow := testUserCopyRow(fmt.Sprintf("%032x", 1), "alice@example.com")
			alteredRow := append([]sql.NullString(nil), conflictRow...)
			alteredRow[1] = sql.NullString{String: "tampered@example.com", Valid: true}

			pages := [][][]sql.NullString{
				{conflictRow},
				{testUserCopyRow(fmt.Sprintf("%032x", 2), "bob@example.com")},
				{testUserCopyRow(fmt.Sprintf("%032x", 3), "carol@example.com")},
			}
			source := &stubCursorTx{pages: pages}
			state := &stubTargetPageState{
				table: users,
				stored: map[string][]sql.NullString{
					rowKey(conflictRow[:1]): alteredRow,
				},
				execDelay: 25 * time.Millisecond,
			}

			_, err := copyPages(t.Context(), source, openStubTargetPageDB(t, state), users)
			if !errors.Is(err, errCopyConflict) {
				t.Fatalf("err = %v, want errCopyConflict", err)
			}
		},
	)
}

type stubCursorTx struct {
	pgx.Tx
	pages     [][][]sql.NullString
	nextPage  int
	declared  bool
	closed    bool
	fetchCall int
}

func (tx *stubCursorTx) Exec(
	ctx context.Context,
	sqlText string,
	_ ...any,
) (pgconn.CommandTag, error) {
	if err := ctx.Err(); err != nil {
		return pgconn.CommandTag{}, err
	}

	if strings.HasPrefix(sqlText, "DECLARE "+copyCursor) {
		tx.declared = true

		return pgconn.CommandTag{}, nil
	}

	if sqlText == "CLOSE "+copyCursor {
		tx.closed = true

		return pgconn.CommandTag{}, nil
	}

	return pgconn.CommandTag{}, fmt.Errorf("unexpected cursor Exec: %s", sqlText)
}

func (tx *stubCursorTx) Query(
	ctx context.Context,
	sqlText string,
	_ ...any,
) (pgx.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if !strings.HasPrefix(sqlText, "FETCH FORWARD ") {
		return nil, fmt.Errorf("unexpected cursor Query: %s", sqlText)
	}

	tx.fetchCall++
	if tx.nextPage >= len(tx.pages) {
		return &stubPGXRows{rows: nil, index: -1}, nil
	}

	page := tx.pages[tx.nextPage]
	tx.nextPage++

	return &stubPGXRows{rows: page, index: -1}, nil
}

type stubPGXRows struct {
	pgx.Rows
	rows  [][]sql.NullString
	index int
}

func (r *stubPGXRows) Close() {}

func (r *stubPGXRows) Err() error { return nil }

func (r *stubPGXRows) Next() bool {
	r.index++

	return r.index < len(r.rows)
}

func (r *stubPGXRows) Scan(dest ...any) error {
	row := r.rows[r.index]
	if len(dest) != len(row) {
		return fmt.Errorf("scan dest count %d != row count %d", len(dest), len(row))
	}

	for index, value := range row {
		target, ok := dest[index].(*sql.NullString)
		if !ok {
			return fmt.Errorf("scan dest %d has type %T, want *sql.NullString", index, dest[index])
		}

		*target = value
	}

	return nil
}
