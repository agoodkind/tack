package auditmigration

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestWriteTargetPageBehavior(t *testing.T) {
	t.Parallel()

	users := findHistoricalTable(t, "tack.users")
	rowAlice := testUserCopyRow("00112233445566778899aabbccddeeff", "alice@example.com")
	rowBob := testUserCopyRow("ffeeddccbbaa99887766554433221100", "bob@example.com")
	page := [][]sql.NullString{rowAlice, rowBob}

	t.Run(
		"skips insert when all page rows already exist",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTargetPageState{
				table: users,
				stored: map[string][]sql.NullString{
					rowKey(rowAlice[:1]): rowAlice,
					rowKey(rowBob[:1]):   rowBob,
				},
			}
			err := writeTargetPage(t.Context(), openStubTargetPageDB(t, state), users, page)
			requireCopySuccess(t, err)

			if state.execCount != 0 {
				t.Fatalf("execCount = %d, want 0", state.execCount)
			}

			if state.queryCount != 1 {
				t.Fatalf("queryCount = %d, want 1", state.queryCount)
			}

			if !state.committed {
				t.Fatal("expected transaction to commit")
			}
		},
	)

	t.Run(
		"inserts and verifies missing rows",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTargetPageState{
				table:  users,
				stored: map[string][]sql.NullString{},
			}
			err := writeTargetPage(t.Context(), openStubTargetPageDB(t, state), users, page)
			requireCopySuccess(t, err)

			if state.execCount != 1 {
				t.Fatalf("execCount = %d, want 1", state.execCount)
			}

			if state.queryCount != 2 {
				t.Fatalf("queryCount = %d, want 2", state.queryCount)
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
		"inserts remaining rows on partial page",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTargetPageState{
				table: users,
				stored: map[string][]sql.NullString{
					rowKey(rowAlice[:1]): rowAlice,
				},
			}
			err := writeTargetPage(t.Context(), openStubTargetPageDB(t, state), users, page)
			requireCopySuccess(t, err)

			if state.execCount != 1 || state.queryCount != 2 || !state.committed {
				t.Fatalf(
					"execCount=%d queryCount=%d committed=%t, want 1, 2, true",
					state.execCount,
					state.queryCount,
					state.committed,
				)
			}

			if len(state.stored) != 2 {
				t.Fatalf("stored = %d, want 2", len(state.stored))
			}
		},
	)

	t.Run(
		"detects column mismatch without writing when all keys exist",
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
			err := writeTargetPage(t.Context(), openStubTargetPageDB(t, state), users, page)
			if !errors.Is(
				err,
				errCopyConflict,
			) || !strings.Contains(err.Error(), "in column email") {
				t.Fatalf("err = %v, want conflict in column email", err)
			}

			if state.execCount != 0 || state.queryCount != 1 || state.committed {
				t.Fatalf(
					"execCount=%d queryCount=%d committed=%t, want 0, 1, false",
					state.execCount,
					state.queryCount,
					state.committed,
				)
			}
		},
	)

	t.Run(
		"detects unique key conflict after insert",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTargetPageState{
				table:          users,
				stored:         map[string][]sql.NullString{},
				skipInsertKeys: map[string]bool{rowKey(rowBob[:1]): true},
			}
			err := writeTargetPage(t.Context(), openStubTargetPageDB(t, state), users, page)
			if !errors.Is(err, errCopyConflict) ||
				!strings.Contains(err.Error(), "matches another row's unique key") {
				t.Fatalf("err = %v, want unique key conflict", err)
			}

			if state.execCount != 1 || state.queryCount != 2 || state.committed {
				t.Fatalf(
					"execCount=%d queryCount=%d committed=%t, want 1, 2, false",
					state.execCount,
					state.queryCount,
					state.committed,
				)
			}
		},
	)
}

func testUserCopyRow(idHex, email string) []sql.NullString {
	nullField := sql.NullString{String: "", Valid: false}

	return []sql.NullString{
		{String: idHex, Valid: true},
		{String: email, Valid: true},
		nullField,
		nullField,
		{String: "1", Valid: true},
		{String: "2026-01-01 00:00:00.000000", Valid: true},
		{String: "2026-01-01 00:00:00.000000", Valid: true},
	}
}
