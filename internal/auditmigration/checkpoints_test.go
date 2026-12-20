package auditmigration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestCheckpointsPersistResumeAndCleanUp(t *testing.T) {
	t.Parallel()

	source := newStubLedgerSource()
	targetState := newStubLedgerTarget()
	targetDB := openStubLedgerTargetDB(t, targetState)

	// Populate several tables (leaving audit.events and audit.chain_heads empty
	// so audit.VerifyTiDBChains succeeds against the stub target).
	user1 := testUserCopyRow(fmt.Sprintf("%032x", 1), "alice@example.com")
	user2 := testUserCopyRow(fmt.Sprintf("%032x", 2), "bob@example.com")
	source.rows["public.users"] = [][]sql.NullString{user1, user2}

	token1 := testAPITokenCopyRow(
		fmt.Sprintf("%032x", 11),
		fmt.Sprintf("%032x", 1),
		fmt.Sprintf("%064x", 11),
	)
	token2 := testAPITokenCopyRow(
		fmt.Sprintf("%032x", 12),
		fmt.Sprintf("%032x", 2),
		fmt.Sprintf("%064x", 12),
	)
	source.rows["public.api_tokens"] = [][]sql.NullString{token1, token2}

	pii1 := testPIICopyRow(fmt.Sprintf("%032x", 21), fmt.Sprintf("%032x", 1))
	source.rows["audit.pii"] = [][]sql.NullString{pii1}

	projected1 := []sql.NullString{
		{String: fmt.Sprintf("%032x", 31), Valid: true},
		{String: "2026-01-01 00:00:00.000000", Valid: true},
	}
	source.rows["audit.projected_events"] = [][]sql.NullString{projected1}

	// Run 1: fail on audit.pii so earlier tables (including tack.users) persist
	// checkpoints while audit.migration_checkpoints remains intact.
	targetState.failInsertTable["audit.pii"] = errors.New("simulated TiDB failure on audit.pii")

	_, err := copyLedger(t.Context(), source, targetDB, true)
	if err == nil {
		t.Fatal("first copyLedger run unexpectedly succeeded")
	}

	targetState.mu.Lock()
	if !targetState.checkpointTableExists {
		t.Fatal("checkpoint table should remain after partial failure")
	}

	if targetState.dropCheckpointCalls != 0 {
		t.Fatalf(
			"dropCheckpointCalls = %d, want 0 after partial failure",
			targetState.dropCheckpointCalls,
		)
	}

	usersCP, hasUsersCP := targetState.checkpoints["tack.users"]
	if !hasUsersCP || usersCP.sourceRows != 2 || usersCP.targetRows != 2 {
		t.Fatalf("tack.users checkpoint = %+v (found=%t), want {2 2}", usersCP, hasUsersCP)
	}

	if _, hasPIICP := targetState.checkpoints["audit.pii"]; hasPIICP {
		t.Fatal("failed table audit.pii should not have a saved checkpoint")
	}

	// Verify tack.users finished before any other table began.
	if targetState.usersCompletedSeq == 0 || targetState.earliestOtherStartSeq == 0 ||
		targetState.usersCompletedSeq >= targetState.earliestOtherStartSeq {
		t.Fatalf(
			"expected tack.users (completed seq %d) to finish before other tables (earliest start seq %d)",
			targetState.usersCompletedSeq,
			targetState.earliestOtherStartSeq,
		)
	}

	// Seed a stale checkpoint for tack.api_tokens with 2 rows while keeping only
	// 1 row in target so resume detects the count mismatch and falls back to copy.
	targetState.checkpoints["tack.api_tokens"] = tableCheckpoint{sourceRows: 2, targetRows: 2}
	targetState.tables["tack.api_tokens"] = map[string][]sql.NullString{
		rowKey(token1[:1]): token1,
	}
	delete(targetState.failInsertTable, "audit.pii")
	targetState.mu.Unlock()

	source.resetCounters()

	// Run 2: tack.users should resume without opening a cursor; tack.api_tokens
	// should fall back to cursor copy; audit.pii should copy; and full completion
	// should drop audit.migration_checkpoints.
	report, err := copyLedger(t.Context(), source, targetDB, true)
	requireCopySuccess(t, err)

	tables := historicalTables()
	if len(report) != len(tables) {
		t.Fatalf("report len = %d, want %d", len(report), len(tables))
	}

	for index, table := range tables {
		if report[index].Table != table.target {
			t.Fatalf("report[%d].Table = %s, want %s", index, report[index].Table, table.target)
		}
	}

	assertCopyCount(t, report, "tack.users", 2, 2)
	assertCopyCount(t, report, "tack.api_tokens", 2, 2)
	assertCopyCount(t, report, "audit.pii", 1, 1)
	assertCopyCount(t, report, "audit.projected_events", 1, 1)

	source.mu.Lock()
	usersCursorOpens := source.cursorOpens["public.users"]
	tokensCursorOpens := source.cursorOpens["public.api_tokens"]
	piiCursorOpens := source.cursorOpens["audit.pii"]
	source.mu.Unlock()

	if usersCursorOpens != 0 {
		t.Fatalf(
			"public.users cursorOpens = %d, want 0 (resumed from checkpoint)",
			usersCursorOpens,
		)
	}

	if tokensCursorOpens != 1 {
		t.Fatalf(
			"public.api_tokens cursorOpens = %d, want 1 (count mismatch fallback)",
			tokensCursorOpens,
		)
	}

	if piiCursorOpens != 1 {
		t.Fatalf("audit.pii cursorOpens = %d, want 1 (not yet checkpointed)", piiCursorOpens)
	}

	targetState.mu.Lock()
	defer targetState.mu.Unlock()

	if targetState.checkpointTableExists {
		t.Fatal("checkpoint table should be dropped after full completion")
	}

	if targetState.dropCheckpointCalls != 1 {
		t.Fatalf("dropCheckpointCalls = %d, want 1", targetState.dropCheckpointCalls)
	}

	if len(targetState.tables["tack.api_tokens"]) != 2 {
		t.Fatalf(
			"tack.api_tokens target rows = %d, want 2",
			len(targetState.tables["tack.api_tokens"]),
		)
	}
}

func TestCheckpointsPreservedWhenChainVerificationFails(t *testing.T) {
	t.Parallel()

	source := newStubLedgerSource()
	targetState := newStubLedgerTarget()
	targetState.failVerifyChains = errors.New("simulated chain verification failure")
	targetDB := openStubLedgerTargetDB(t, targetState)

	source.rows["public.users"] = [][]sql.NullString{
		testUserCopyRow(fmt.Sprintf("%032x", 1), "alice@example.com"),
	}

	_, err := copyLedger(t.Context(), source, targetDB, true)
	if err == nil || !strings.Contains(err.Error(), "verify the copied TiDB ledger") {
		t.Fatalf("err = %v, want chain verification error", err)
	}

	targetState.mu.Lock()
	defer targetState.mu.Unlock()

	if !targetState.checkpointTableExists {
		t.Fatal("checkpoint table must remain intact when VerifyTiDBChains fails")
	}

	if targetState.dropCheckpointCalls != 0 {
		t.Fatalf("dropCheckpointCalls = %d, want 0", targetState.dropCheckpointCalls)
	}

	if len(targetState.checkpoints) != len(historicalTables()) {
		t.Fatalf(
			"saved checkpoints = %d, want %d",
			len(targetState.checkpoints),
			len(historicalTables()),
		)
	}
}

func TestDryRunDoesNotCreateOrDropCheckpoints(t *testing.T) {
	t.Parallel()

	source := newStubLedgerSource()
	targetState := newStubLedgerTarget()
	targetDB := openStubLedgerTargetDB(t, targetState)

	source.rows["public.users"] = [][]sql.NullString{
		testUserCopyRow(fmt.Sprintf("%032x", 1), "alice@example.com"),
	}

	report, err := copyLedger(t.Context(), source, targetDB, false)
	requireCopySuccess(t, err)
	assertCopyCount(t, report, "tack.users", 1, 0)

	targetState.mu.Lock()
	defer targetState.mu.Unlock()

	if targetState.checkpointTableExists || targetState.ensureCheckpointCalls != 0 ||
		targetState.dropCheckpointCalls != 0 {
		t.Fatalf(
			"dry run touched checkpoints: exists=%t ensure=%d drop=%d",
			targetState.checkpointTableExists,
			targetState.ensureCheckpointCalls,
			targetState.dropCheckpointCalls,
		)
	}
}

func testAPITokenCopyRow(idHex, userIDHex, hashHex string) []sql.NullString {
	nullField := sql.NullString{String: "", Valid: false}

	return []sql.NullString{
		{String: idHex, Valid: true},
		{String: userIDHex, Valid: true},
		{String: hashHex, Valid: true},
		{String: "token-label", Valid: true},
		nullField,
		nullField,
		{String: "2026-01-01 00:00:00.000000", Valid: true},
	}
}

func testPIICopyRow(piiRefHex, orgIDHex string) []sql.NullString {
	nullField := sql.NullString{String: "", Valid: false}

	return []sql.NullString{
		{String: piiRefHex, Valid: true},
		{String: "68656c6c6f", Valid: true},
		{String: "0", Valid: true},
		nullField,
		{String: piiRefHex, Valid: true},
		{String: orgIDHex, Valid: true},
	}
}

type stubLedgerSource struct {
	mu          sync.Mutex
	rows        map[string][][]sql.NullString
	cursorOpens map[string]int
}

func newStubLedgerSource() *stubLedgerSource {
	return &stubLedgerSource{
		rows:        make(map[string][][]sql.NullString),
		cursorOpens: make(map[string]int),
	}
}

func (s *stubLedgerSource) resetCounters() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cursorOpens = make(map[string]int)
}

func (s *stubLedgerSource) BeginTx(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return &stubLedgerSourceTx{source: s}, nil
}

type stubLedgerSourceTx struct {
	pgx.Tx
	source    *stubLedgerSource
	cursor    string
	remaining [][]sql.NullString
}

func (*stubLedgerSourceTx) Commit(context.Context) error { return nil }

func (*stubLedgerSourceTx) Rollback(context.Context) error { return nil }

func (tx *stubLedgerSourceTx) QueryRow(ctx context.Context, sqlText string, _ ...any) pgx.Row {
	if err := ctx.Err(); err != nil {
		return stubPGXSingleRow{err: err}
	}

	if strings.Contains(sqlText, "public.ops_outbox") {
		return stubPGXSingleRow{boolVal: false, isBool: true}
	}

	if tableName, ok := strings.CutPrefix(strings.TrimSpace(sqlText), "SELECT count(*) FROM "); ok {
		tx.source.mu.Lock()
		count := int64(len(tx.source.rows[tableName]))
		tx.source.mu.Unlock()

		return stubPGXSingleRow{intVal: count}
	}

	return stubPGXSingleRow{err: fmt.Errorf("unexpected source QueryRow: %s", sqlText)}
}

func (tx *stubLedgerSourceTx) Exec(
	ctx context.Context,
	sqlText string,
	_ ...any,
) (pgconn.CommandTag, error) {
	if err := ctx.Err(); err != nil {
		return pgconn.CommandTag{}, err
	}

	if strings.HasPrefix(sqlText, "DECLARE "+copyCursor) {
		marker := " FROM "
		index := strings.LastIndex(sqlText, marker)
		if index < 0 {
			return pgconn.CommandTag{}, fmt.Errorf("missing FROM in DECLARE: %s", sqlText)
		}

		tableName := strings.TrimSpace(sqlText[index+len(marker):])
		tx.source.mu.Lock()
		tx.source.cursorOpens[tableName]++
		rows := append([][]sql.NullString(nil), tx.source.rows[tableName]...)
		tx.source.mu.Unlock()

		tx.cursor = tableName
		tx.remaining = rows

		return pgconn.CommandTag{}, nil
	}

	if sqlText == "CLOSE "+copyCursor {
		tx.cursor = ""
		tx.remaining = nil

		return pgconn.CommandTag{}, nil
	}

	return pgconn.CommandTag{}, fmt.Errorf("unexpected source Exec: %s", sqlText)
}

func (tx *stubLedgerSourceTx) Query(
	ctx context.Context,
	sqlText string,
	_ ...any,
) (pgx.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if !strings.HasPrefix(sqlText, "FETCH FORWARD ") {
		return nil, fmt.Errorf("unexpected source Query: %s", sqlText)
	}

	if len(tx.remaining) == 0 {
		return &stubPGXRows{rows: nil, index: -1}, nil
	}

	batchSize := min(copyPageSize, len(tx.remaining))
	page := tx.remaining[:batchSize]
	tx.remaining = tx.remaining[batchSize:]

	return &stubPGXRows{rows: page, index: -1}, nil
}

type stubPGXSingleRow struct {
	boolVal bool
	isBool  bool
	intVal  int64
	err     error
}

func (r stubPGXSingleRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	if r.isBool {
		target, ok := dest[0].(*bool)
		if !ok {
			return fmt.Errorf("expected *bool, got %T", dest[0])
		}

		*target = r.boolVal

		return nil
	}

	target, ok := dest[0].(*int64)
	if !ok {
		return fmt.Errorf("expected *int64, got %T", dest[0])
	}

	*target = r.intVal

	return nil
}

type stubLedgerTarget struct {
	mu                    sync.Mutex
	tableDefs             map[string]copyTable
	tables                map[string]map[string][]sql.NullString
	checkpoints           map[string]tableCheckpoint
	checkpointTableExists bool
	ensureCheckpointCalls int
	dropCheckpointCalls   int
	failInsertTable       map[string]error
	failVerifyChains      error
	eventSeq              int
	usersCompletedSeq     int
	earliestOtherStartSeq int
}

func newStubLedgerTarget() *stubLedgerTarget {
	defs := make(map[string]copyTable)
	tables := make(map[string]map[string][]sql.NullString)

	for _, table := range historicalTables() {
		defs[table.target] = table
		tables[table.target] = make(map[string][]sql.NullString)
	}

	return &stubLedgerTarget{
		tableDefs:       defs,
		tables:          tables,
		checkpoints:     make(map[string]tableCheckpoint),
		failInsertTable: make(map[string]error),
	}
}

func openStubLedgerTargetDB(t *testing.T, state *stubLedgerTarget) *sql.DB {
	t.Helper()

	database := sql.OpenDB(stubLedgerTargetConnector{state: state})
	t.Cleanup(func() { _ = database.Close() })

	return database
}

type stubLedgerTargetConnector struct {
	state *stubLedgerTarget
}

func (c stubLedgerTargetConnector) Connect(context.Context) (driver.Conn, error) {
	return &stubLedgerTargetConn{state: c.state}, nil
}

func (stubLedgerTargetConnector) Driver() driver.Driver { return stubTargetPageDriver{} }

type stubLedgerTargetConn struct {
	state *stubLedgerTarget
}

func (*stubLedgerTargetConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("Prepare not supported")
}

func (*stubLedgerTargetConn) Close() error { return nil }

func (*stubLedgerTargetConn) Begin() (driver.Tx, error) {
	return nil, errors.New("Begin not supported")
}

func (c *stubLedgerTargetConn) BeginTx(
	ctx context.Context,
	_ driver.TxOptions,
) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return stubLedgerTargetTx{}, nil
}

type stubLedgerTargetTx struct{}

func (stubLedgerTargetTx) Commit() error { return nil }

func (stubLedgerTargetTx) Rollback() error { return nil }

func (c *stubLedgerTargetConn) ExecContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	trimmed := strings.TrimSpace(query)

	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	if strings.HasPrefix(trimmed, "CREATE TABLE IF NOT EXISTS "+checkpointTableName) {
		c.state.checkpointTableExists = true
		c.state.ensureCheckpointCalls++

		return driver.RowsAffected(0), nil
	}

	if trimmed == "DROP TABLE IF EXISTS "+checkpointTableName {
		c.state.checkpointTableExists = false
		c.state.checkpoints = make(map[string]tableCheckpoint)
		c.state.dropCheckpointCalls++

		return driver.RowsAffected(0), nil
	}

	if strings.HasPrefix(trimmed, "INSERT INTO "+checkpointTableName) {
		if !c.state.checkpointTableExists {
			return nil, errors.New("checkpoint table does not exist")
		}

		tableName := fmt.Sprint(args[0].Value)
		sourceRows := args[1].Value.(int64)
		targetRows := args[2].Value.(int64)
		c.state.checkpoints[tableName] = tableCheckpoint{
			sourceRows: sourceRows,
			targetRows: targetRows,
		}
		if tableName == "tack.users" && c.state.usersCompletedSeq == 0 {
			c.state.eventSeq++
			c.state.usersCompletedSeq = c.state.eventSeq
		}

		return driver.RowsAffected(1), nil
	}

	if strings.HasPrefix(trimmed, "INSERT INTO ") {
		rest := strings.TrimPrefix(trimmed, "INSERT INTO ")
		tableName, _, _ := strings.Cut(rest, " ")
		if tableName != "tack.users" && c.state.earliestOtherStartSeq == 0 {
			c.state.eventSeq++
			c.state.earliestOtherStartSeq = c.state.eventSeq
		}

		if err := c.state.failInsertTable[tableName]; err != nil {
			return nil, err
		}

		table, ok := c.state.tableDefs[tableName]
		if !ok {
			return nil, fmt.Errorf("unknown target table %s", tableName)
		}

		columnCount := len(table.columns)
		var inserted int64

		for offset := 0; offset < len(args); offset += columnCount {
			row := make([]sql.NullString, columnCount)
			for index := range columnCount {
				row[index] = nullStringFromDriverValue(args[offset+index].Value)
			}

			key := rowKey(row[:table.keys])
			if _, exists := c.state.tables[tableName][key]; exists {
				continue
			}

			c.state.tables[tableName][key] = row
			inserted++
		}

		return driver.RowsAffected(inserted), nil
	}

	return nil, fmt.Errorf("unexpected target ExecContext: %s", trimmed)
}

func (c *stubLedgerTargetConn) QueryContext(
	ctx context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	trimmed := strings.TrimSpace(query)

	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	if strings.Contains(trimmed, "audit.outbox_groups") {
		return &stubTargetPageRows{
			columns: []string{"group_id"},
			rows:    [][]driver.Value{{int64(0)}},
		}, nil
	}

	if strings.Contains(trimmed, "FROM "+checkpointTableName) {
		if !c.state.checkpointTableExists {
			return nil, errors.New("checkpoint table does not exist")
		}

		rows := make([][]driver.Value, 0, len(c.state.checkpoints))
		for tableName, cp := range c.state.checkpoints {
			rows = append(rows, []driver.Value{tableName, cp.sourceRows, cp.targetRows})
		}

		return &stubTargetPageRows{
			columns: []string{"table_name", "source_rows", "target_rows"},
			rows:    rows,
		}, nil
	}

	if strings.Contains(trimmed, "FROM audit.chain_heads") &&
		!strings.Contains(trimmed, "WHERE ") &&
		!strings.HasPrefix(strings.ToLower(trimmed), "select count(*)") {
		if c.state.failVerifyChains != nil {
			return nil, c.state.failVerifyChains
		}

		return &stubTargetPageRows{
			columns: []string{"org_id", "shard", "last_seq", "last_hash"},
			rows:    nil,
		}, nil
	}

	lower := strings.ToLower(trimmed)
	if tableName, ok := strings.CutPrefix(lower, "select count(*) from "); ok {
		if tableName != "tack.users" && c.state.earliestOtherStartSeq == 0 {
			c.state.eventSeq++
			c.state.earliestOtherStartSeq = c.state.eventSeq
		}

		count := int64(len(c.state.tables[tableName]))

		return &stubTargetPageRows{
			columns: []string{"count"},
			rows:    [][]driver.Value{{count}},
		}, nil
	}

	if strings.Contains(trimmed, " FROM ") && strings.Contains(trimmed, " WHERE ") {
		_, afterFrom, _ := strings.Cut(trimmed, " FROM ")
		tableName, _, _ := strings.Cut(afterFrom, " WHERE ")
		tableName = strings.TrimSpace(tableName)
		if tableName != "tack.users" && c.state.earliestOtherStartSeq == 0 {
			c.state.eventSeq++
			c.state.earliestOtherStartSeq = c.state.eventSeq
		}

		table, ok := c.state.tableDefs[tableName]
		if !ok {
			return nil, fmt.Errorf("unknown target verify table %s", tableName)
		}

		// Slight delay for non-users tables exercises concurrent workers cleanly.
		if tableName == "tack.users" {
			time.Sleep(time.Millisecond)
		}

		columns := make([]string, len(table.columns))
		for index, column := range table.columns {
			columns[index] = column.name
		}

		rows := make([][]driver.Value, 0)

		for offset := 0; offset < len(args); offset += table.keys {
			keyFields := make([]sql.NullString, table.keys)
			for index := range table.keys {
				keyFields[index] = nullStringFromDriverValue(args[offset+index].Value)
			}

			storedRow, found := c.state.tables[tableName][rowKey(keyFields)]
			if !found {
				continue
			}

			values := make([]driver.Value, len(storedRow))
			for index, field := range storedRow {
				if field.Valid {
					values[index] = field.String
				}
			}

			rows = append(rows, values)
		}

		return &stubTargetPageRows{columns: columns, rows: rows}, nil
	}

	return nil, fmt.Errorf("unexpected target QueryContext: %s", trimmed)
}

var (
	_ driver.Rows = (*stubTargetPageRows)(nil)
	_             = io.EOF
)
