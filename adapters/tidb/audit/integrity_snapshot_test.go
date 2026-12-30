package audit

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

func TestVerifyTiDBChainsEmpty(t *testing.T) {
	t.Parallel()

	state := &stubTiDBVerifyState{
		heads:       nil,
		chains:      map[auditChainKey][]coreaudit.Row{},
		totalEvents: 0,
	}
	pool := openStubTiDBVerifyDB(t, state)

	if err := VerifyTiDBChains(t.Context(), pool); err != nil {
		t.Fatalf("VerifyTiDBChains on empty database: %v", err)
	}

	if state.txIsolation != sql.LevelRepeatableRead {
		t.Fatalf("isolation = %v, want %v", state.txIsolation, sql.LevelRepeatableRead)
	}

	if !state.committed {
		t.Fatal("expected snapshot transaction to commit")
	}

	if len(state.queriedKeys) != 0 {
		t.Fatalf("queried %d chains on empty database, want 0", len(state.queriedKeys))
	}
}

func TestVerifyTiDBChainsMultiChainDeterministicOrder(t *testing.T) {
	t.Parallel()

	orgLow := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	orgHigh := uuid.MustParse("ffffffff-ffff-7000-8000-000000000002")

	keyLowShard0 := auditChainKey{organization: orgLow, shard: 0}
	keyLowShard2 := auditChainKey{organization: orgLow, shard: 2}
	keyHighShard1 := auditChainKey{organization: orgHigh, shard: 1}

	rowsLow0, headLow0 := buildTestAuditChain(t, orgLow, 0, 2)
	rowsLow2, headLow2 := buildTestAuditChain(t, orgLow, 2, 1)
	rowsHigh1, headHigh1 := buildTestAuditChain(t, orgHigh, 1, 3)

	state := &stubTiDBVerifyState{
		heads: []stubTiDBHeadRow{
			{key: keyHighShard1, head: headHigh1},
			{key: keyLowShard2, head: headLow2},
			{key: keyLowShard0, head: headLow0},
		},
		chains: map[auditChainKey][]coreaudit.Row{
			keyLowShard0:  rowsLow0,
			keyLowShard2:  rowsLow2,
			keyHighShard1: rowsHigh1,
		},
		totalEvents: int64(len(rowsLow0) + len(rowsLow2) + len(rowsHigh1)),
	}
	pool := openStubTiDBVerifyDB(t, state)

	if err := VerifyTiDBChains(t.Context(), pool); err != nil {
		t.Fatalf("VerifyTiDBChains multi-chain: %v", err)
	}

	wantOrder := []auditChainKey{keyLowShard0, keyLowShard2, keyHighShard1}
	if !slices.Equal(state.queriedKeys, wantOrder) {
		t.Fatalf("queried key order = %v, want %v", state.queriedKeys, wantOrder)
	}

	if state.overlapErrors != 0 {
		t.Fatalf("detected %d overlapping unclosed row sets", state.overlapErrors)
	}

	if state.openRows != 0 {
		t.Fatalf("left %d row sets open", state.openRows)
	}

	if !state.committed {
		t.Fatal("expected snapshot transaction to commit")
	}
}

func TestVerifyTiDBChainsDetectsIntegrityFailures(t *testing.T) {
	t.Parallel()

	orgID := uuid.MustParse("01960000-0000-7000-8000-000000000010")
	key := auditChainKey{organization: orgID, shard: 1}

	t.Run(
		"sequence gap",
		func(t *testing.T) {
			t.Parallel()

			rows, head := buildTestAuditChain(t, orgID, 1, 3)
			gapped := []coreaudit.Row{rows[0], rows[2]}
			state := &stubTiDBVerifyState{
				heads:       []stubTiDBHeadRow{{key: key, head: head}},
				chains:      map[auditChainKey][]coreaudit.Row{key: gapped},
				totalEvents: int64(len(gapped)),
			}
			err := VerifyTiDBChains(t.Context(), openStubTiDBVerifyDB(t, state))
			assertTiDBVerifyFailure(t, err, "breaks the chain")
		},
	)

	t.Run(
		"broken prev hash",
		func(t *testing.T) {
			t.Parallel()

			rows, head := buildTestAuditChain(t, orgID, 1, 2)
			rows[1].PrevHash = append([]byte(nil), rows[1].PrevHash...)
			rows[1].PrevHash[0] ^= 0xff
			state := &stubTiDBVerifyState{
				heads:       []stubTiDBHeadRow{{key: key, head: head}},
				chains:      map[auditChainKey][]coreaudit.Row{key: rows},
				totalEvents: int64(len(rows)),
			}
			err := VerifyTiDBChains(t.Context(), openStubTiDBVerifyDB(t, state))
			assertTiDBVerifyFailure(t, err, "breaks the chain")
		},
	)

	t.Run(
		"tampered row hash",
		func(t *testing.T) {
			t.Parallel()

			rows, head := buildTestAuditChain(t, orgID, 1, 1)
			rows[0].RowHash = append([]byte(nil), rows[0].RowHash...)
			rows[0].RowHash[0] ^= 0xff
			head.Hash = rows[0].RowHash
			state := &stubTiDBVerifyState{
				heads:       []stubTiDBHeadRow{{key: key, head: head}},
				chains:      map[auditChainKey][]coreaudit.Row{key: rows},
				totalEvents: 1,
			}
			err := VerifyTiDBChains(t.Context(), openStubTiDBVerifyDB(t, state))
			assertTiDBVerifyFailure(t, err, "hash mismatch")
		},
	)

	t.Run(
		"head without events",
		func(t *testing.T) {
			t.Parallel()

			_, head := buildTestAuditChain(t, orgID, 1, 1)
			state := &stubTiDBVerifyState{
				heads:       []stubTiDBHeadRow{{key: key, head: head}},
				chains:      map[auditChainKey][]coreaudit.Row{},
				totalEvents: 0,
			}
			err := VerifyTiDBChains(t.Context(), openStubTiDBVerifyDB(t, state))
			assertTiDBVerifyFailure(t, err, "chain heads lack events")
		},
	)

	t.Run(
		"orphan events without chain head",
		func(t *testing.T) {
			t.Parallel()

			rows, head := buildTestAuditChain(t, orgID, 1, 2)
			state := &stubTiDBVerifyState{
				heads:       []stubTiDBHeadRow{{key: key, head: head}},
				chains:      map[auditChainKey][]coreaudit.Row{key: rows},
				totalEvents: 3,
			}
			err := VerifyTiDBChains(t.Context(), openStubTiDBVerifyDB(t, state))
			assertTiDBVerifyFailure(t, err, "found 3 stored events")
		},
	)

	t.Run(
		"orphan events with zero heads",
		func(t *testing.T) {
			t.Parallel()

			state := &stubTiDBVerifyState{
				heads:       nil,
				chains:      map[auditChainKey][]coreaudit.Row{},
				totalEvents: 1,
			}
			err := VerifyTiDBChains(t.Context(), openStubTiDBVerifyDB(t, state))
			assertTiDBVerifyFailure(t, err, "found 1 stored events")
		},
	)
}

func assertTiDBVerifyFailure(t *testing.T, err error, wantSubstring string) {
	t.Helper()

	if !errors.Is(err, errTiDBChainVerification) {
		t.Fatalf("err = %v, want wrapping %v", err, errTiDBChainVerification)
	}

	if !strings.Contains(err.Error(), wantSubstring) {
		t.Fatalf("err = %q, want substring %q", err.Error(), wantSubstring)
	}
}
