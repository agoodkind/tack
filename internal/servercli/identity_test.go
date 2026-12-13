package servercli

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestTiDBOrgsExistInDBHandlesMissingTableAndErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	missingTableErr := &mysql.MySQLError{
		Number:   mysqlTableDoesNotExist,
		SQLState: [5]byte{'4', '2', 'S', '0', '2'},
		Message:  "Table 'tack.org_members' doesn't exist",
	}
	accessDeniedErr := &mysql.MySQLError{
		Number:   1142,
		SQLState: [5]byte{'4', '2', '0', '0', '0'},
		Message:  "SELECT command denied to user 'tack_app'@'%' for table 'org_members'",
	}
	connectionErr := errors.New("dial tcp 127.0.0.1:4000: connection refused")

	cases := []struct {
		name         string
		rowExists    bool
		queryErr     error
		wantExists   bool
		wantErr      error
		wantMySQLErr uint16
	}{
		{
			name:         "missing org_members table returns false without error",
			rowExists:    false,
			queryErr:     missingTableErr,
			wantExists:   false,
			wantErr:      nil,
			wantMySQLErr: 0,
		},
		{
			name:         "wrapped missing table error returns false without error",
			rowExists:    false,
			queryErr:     fmt.Errorf("query org_members: %w", missingTableErr),
			wantExists:   false,
			wantErr:      nil,
			wantMySQLErr: 0,
		},
		{
			name:         "other MySQL errors propagate",
			rowExists:    false,
			queryErr:     accessDeniedErr,
			wantExists:   false,
			wantErr:      nil,
			wantMySQLErr: accessDeniedErr.Number,
		},
		{
			name:         "connection and non-MySQL errors propagate",
			rowExists:    false,
			queryErr:     connectionErr,
			wantExists:   false,
			wantErr:      connectionErr,
			wantMySQLErr: 0,
		},
		{
			name:         "existing membership row returns true",
			rowExists:    true,
			queryErr:     nil,
			wantExists:   true,
			wantErr:      nil,
			wantMySQLErr: 0,
		},
		{
			name:         "empty org_members table returns false",
			rowExists:    false,
			queryErr:     nil,
			wantExists:   false,
			wantErr:      nil,
			wantMySQLErr: 0,
		},
	}

	for _, testCase := range cases {
		t.Run(
			testCase.name,
			func(t *testing.T) {
				t.Parallel()

				database := openStubTiDB(t, testCase.rowExists, testCase.queryErr)
				exists, err := tiDBOrgsExistInDB(ctx, database)
				if exists != testCase.wantExists {
					t.Fatalf("exists = %t, want %t", exists, testCase.wantExists)
				}

				if testCase.wantErr != nil {
					if !errors.Is(err, testCase.wantErr) {
						t.Fatalf("err = %v, want error wrapping %v", err, testCase.wantErr)
					}

					return
				}

				if testCase.wantMySQLErr != 0 {
					databaseError, ok := errors.AsType[*mysql.MySQLError](err)
					if !ok || databaseError.Number != testCase.wantMySQLErr {
						t.Fatalf("err = %v, want MySQL error %d", err, testCase.wantMySQLErr)
					}

					return
				}

				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			},
		)
	}
}

func openStubTiDB(t *testing.T, exists bool, queryErr error) *sql.DB {
	t.Helper()

	database := sql.OpenDB(stubTiDBConnector{
		exists:   exists,
		queryErr: queryErr,
	})
	t.Cleanup(func() { _ = database.Close() })

	return database
}

type stubTiDBConnector struct {
	exists   bool
	queryErr error
}

func (connector stubTiDBConnector) Connect(context.Context) (driver.Conn, error) {
	return stubTiDBConn{exists: connector.exists, queryErr: connector.queryErr}, nil
}

func (stubTiDBConnector) Driver() driver.Driver { return stubTiDBDriver{} }

type stubTiDBDriver struct{}

func (stubTiDBDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("stubTiDBDriver.Open is not supported")
}

type stubTiDBConn struct {
	exists   bool
	queryErr error
}

func (stubTiDBConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("stubTiDBConn.Prepare is not supported")
}

func (stubTiDBConn) Close() error { return nil }

func (stubTiDBConn) Begin() (driver.Tx, error) {
	return nil, errors.New("stubTiDBConn.Begin is not supported")
}

func (conn stubTiDBConn) QueryContext(
	_ context.Context,
	_ string,
	_ []driver.NamedValue,
) (driver.Rows, error) {
	if conn.queryErr != nil {
		return nil, conn.queryErr
	}

	return &stubTiDBRows{exists: conn.exists, done: false}, nil
}

type stubTiDBRows struct {
	exists bool
	done   bool
}

func (*stubTiDBRows) Columns() []string { return []string{"exists"} }

func (*stubTiDBRows) Close() error { return nil }

func (rows *stubTiDBRows) Next(dest []driver.Value) error {
	if rows.done {
		return io.EOF
	}

	rows.done = true
	dest[0] = rows.exists

	return nil
}
