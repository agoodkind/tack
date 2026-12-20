package auditmigration

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"
)

var errStubTransientWrite = errors.New("transient TiDB write failure")

type stubTargetPageState struct {
	mu                 sync.Mutex
	table              copyTable
	stored             map[string][]sql.NullString
	skipInsertKeys     map[string]bool
	failExecRemaining  int
	transientFailures  int
	execDelay          time.Duration
	activeExecs        int
	maxConcurrentExecs int
	queryCount         int
	execCount          int
	commitCount        int
	committed          bool
	rolledBack         bool
}

func openStubTargetPageDB(t *testing.T, state *stubTargetPageState) *sql.DB {
	t.Helper()

	database := sql.OpenDB(stubTargetPageConnector{state: state})
	t.Cleanup(func() { _ = database.Close() })

	return database
}

type stubTargetPageConnector struct {
	state *stubTargetPageState
}

func (c stubTargetPageConnector) Connect(context.Context) (driver.Conn, error) {
	return &stubTargetPageConn{state: c.state}, nil
}

func (stubTargetPageConnector) Driver() driver.Driver { return stubTargetPageDriver{} }

type stubTargetPageDriver struct{}

func (stubTargetPageDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("stubTargetPageDriver.Open is not supported")
}

type stubTargetPageConn struct {
	state *stubTargetPageState
}

func (*stubTargetPageConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("stubTargetPageConn.Prepare is not supported")
}

func (*stubTargetPageConn) Close() error { return nil }

func (*stubTargetPageConn) Begin() (driver.Tx, error) {
	return nil, errors.New("stubTargetPageConn.Begin is not supported")
}

func (c *stubTargetPageConn) BeginTx(
	ctx context.Context,
	_ driver.TxOptions,
) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return &stubTargetPageTx{state: c.state}, nil
}

func (c *stubTargetPageConn) ExecContext(
	ctx context.Context,
	_ string,
	args []driver.NamedValue,
) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	c.state.mu.Lock()
	c.state.execCount++
	c.state.activeExecs++
	if c.state.activeExecs > c.state.maxConcurrentExecs {
		c.state.maxConcurrentExecs = c.state.activeExecs
	}

	delay := c.state.execDelay
	failNow := false
	if c.state.failExecRemaining > 0 {
		c.state.failExecRemaining--
		c.state.transientFailures++
		failNow = true
	}

	c.state.mu.Unlock()

	if delay > 0 {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			c.decrementActiveExec()

			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	c.state.mu.Lock()
	defer func() {
		c.state.activeExecs--
		c.state.mu.Unlock()
	}()

	if failNow {
		return nil, errStubTransientWrite
	}

	columnCount := len(c.state.table.columns)
	if len(args)%columnCount != 0 {
		return nil, fmt.Errorf("unexpected insert arg count %d", len(args))
	}

	var inserted int64

	for offset := 0; offset < len(args); offset += columnCount {
		row := make([]sql.NullString, columnCount)
		for index := range columnCount {
			row[index] = nullStringFromDriverValue(args[offset+index].Value)
		}

		key := rowKey(row[:c.state.table.keys])
		if _, exists := c.state.stored[key]; exists || c.state.skipInsertKeys[key] {
			continue
		}

		c.state.stored[key] = row
		inserted++
	}

	return driver.RowsAffected(inserted), nil
}

func (c *stubTargetPageConn) decrementActiveExec() {
	c.state.mu.Lock()
	c.state.activeExecs--
	c.state.mu.Unlock()
}

func (c *stubTargetPageConn) QueryContext(
	ctx context.Context,
	_ string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	c.state.queryCount++
	keyCount := c.state.table.keys
	if len(args)%keyCount != 0 {
		return nil, fmt.Errorf("unexpected query arg count %d", len(args))
	}

	columns := make([]string, len(c.state.table.columns))
	for index, column := range c.state.table.columns {
		columns[index] = column.name
	}

	rows := make([][]driver.Value, 0)

	for offset := 0; offset < len(args); offset += keyCount {
		keyFields := make([]sql.NullString, keyCount)
		for index := range keyCount {
			keyFields[index] = nullStringFromDriverValue(args[offset+index].Value)
		}

		storedRow, found := c.state.stored[rowKey(keyFields)]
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

	return &stubTargetPageRows{columns: columns, rows: rows, index: 0}, nil
}

func nullStringFromDriverValue(value driver.Value) sql.NullString {
	if value == nil {
		return sql.NullString{String: "", Valid: false}
	}

	text, ok := value.(string)
	if !ok {
		return sql.NullString{String: fmt.Sprint(value), Valid: true}
	}

	return sql.NullString{String: text, Valid: true}
}

type stubTargetPageTx struct {
	state *stubTargetPageState
}

func (tx *stubTargetPageTx) Commit() error {
	tx.state.mu.Lock()
	defer tx.state.mu.Unlock()

	tx.state.committed = true
	tx.state.commitCount++

	return nil
}

func (tx *stubTargetPageTx) Rollback() error {
	tx.state.mu.Lock()
	defer tx.state.mu.Unlock()

	tx.state.rolledBack = true

	return nil
}

type stubTargetPageRows struct {
	columns []string
	rows    [][]driver.Value
	index   int
}

func (r *stubTargetPageRows) Columns() []string { return r.columns }

func (*stubTargetPageRows) Close() error { return nil }

func (r *stubTargetPageRows) Next(dest []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}

	copy(dest, r.rows[r.index])
	r.index++

	return nil
}
