package ops

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
)

type stubSQLDriver struct {
	onQuery         func(query string) (*stubSQLRows, error)
	requireReadOnly bool
	sawReadOnlyTx   bool
	rolledBack      bool
}

func openStubSQLDB(stub *stubSQLDriver) *sql.DB {
	return sql.OpenDB(&stubSQLConnector{stub: stub})
}

type stubSQLConnector struct {
	stub *stubSQLDriver
}

func (c *stubSQLConnector) Connect(context.Context) (driver.Conn, error) {
	return &stubSQLConn{stub: c.stub}, nil
}

func (c *stubSQLConnector) Driver() driver.Driver { return nil }

type stubSQLConn struct {
	stub *stubSQLDriver
}

func (c *stubSQLConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c *stubSQLConn) Close() error                        { return nil }
func (c *stubSQLConn) Begin() (driver.Tx, error)           { return &stubSQLTx{stub: c.stub}, nil }

func (c *stubSQLConn) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.stub.sawReadOnlyTx = opts.ReadOnly
	if c.stub.requireReadOnly && !opts.ReadOnly {
		return nil, errors.New("expected read-only transaction")
	}

	return &stubSQLTx{stub: c.stub}, nil
}

func (c *stubSQLConn) QueryContext(
	_ context.Context,
	query string,
	_ []driver.NamedValue,
) (driver.Rows, error) {
	return c.stub.onQuery(query)
}

type stubSQLTx struct {
	stub *stubSQLDriver
}

func (tx *stubSQLTx) Commit() error { return nil }

func (tx *stubSQLTx) Rollback() error {
	tx.stub.rolledBack = true

	return nil
}

type stubSQLRows struct {
	columns []string
	rows    [][]driver.Value
	index   int
}

func (r *stubSQLRows) Columns() []string { return r.columns }
func (r *stubSQLRows) Close() error      { return nil }

func (r *stubSQLRows) Next(dest []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}

	copy(dest, r.rows[r.index])
	r.index++

	return nil
}
