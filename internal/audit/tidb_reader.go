package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

// NewTiDBReader opens the ledger with a TiDB reader pool. On success the
// reader owns the pool and releases it in Close.
func NewTiDBReader(ctx context.Context, pool *sql.DB) (*Reader, error) {
	if pool == nil {
		return nil, errors.New("TiDB audit reader requires a SQL pool")
	}
	if err := pool.PingContext(ctx); err != nil {
		return nil, tiDBReaderFailure(err)
	}
	return &Reader{pool: nil, tidb: pool}, nil
}

type ledgerRows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close()
}

type tiDBReaderRows struct {
	*sql.Rows
}

func (rows tiDBReaderRows) Close() {
	_ = rows.Rows.Close()
}

func (rows tiDBReaderRows) Err() error {
	return tiDBReaderFailure(rows.Rows.Err())
}

func (r *Reader) configured() bool {
	return r != nil && (r.pool != nil || r.tidb != nil)
}

func (r *Reader) queryLedger(ctx context.Context, query string, arguments ...any) (ledgerRows, error) {
	if !r.configured() {
		return nil, errors.New("audit reader not configured")
	}
	if r.tidb == nil {
		return r.pool.Rows(r.pool.unsanitized.Query(ctx, query, arguments...))
	}

	statement, values := bindTiDBLedgerQuery(query, arguments)
	rows, err := r.tidb.QueryContext(ctx, statement, values...)
	if err != nil {
		return nil, tiDBReaderFailure(err)
	}
	return tiDBReaderRows{Rows: rows}, nil
}

var ledgerParameter = regexp.MustCompile(`\$([1-9][0-9]*)`)
var ledgerLineComment = regexp.MustCompile(`(?m)^[\t ]*--.*$`)

var ledgerTiDBExpressions = strings.NewReplacer(
	"context->>'request_id'", "BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.request_id'))",
	"context->>'trace_id'", "BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.trace_id'))",
	"context->>'operation_class'", "BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.operation_class'))",
	"context->>'phase'", "BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.phase'))",
	"context->'target'->>'node_type'", "BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.target.node_type'))",
	"context->'target'->>'kind' = 'relationship'", "relationship_source IS NOT NULL",
	"context->'target'->>'source_id' = ?", "relationship_source = UNHEX(REPLACE(?, '-', ''))",
	"context->'target'->>'source_id' <> ?", "relationship_source <> UNHEX(REPLACE(?, '-', ''))",
	"context->'target'->>'target_id' = ?", "relationship_target = UNHEX(REPLACE(?, '-', ''))",
	`"offset"`, "`offset`",
)

var ledgerPartitionColumn = regexp.MustCompile(`\bpartition\b`)

// bindTiDBLedgerQuery binds placeholders from internal ledger queries in
// statement order. PostgreSQL can reuse or reorder a numbered argument.
func bindTiDBLedgerQuery(query string, arguments []any) (string, []any) {
	values := make([]any, 0, len(arguments))
	statement := ledgerParameter.ReplaceAllStringFunc(ledgerLineComment.ReplaceAllString(query, ""), func(reference string) string {
		position, _ := strconv.Atoi(reference[1:])
		value := arguments[position-1]
		switch typed := value.(type) {
		case uuid.UUID:
			value = typed[:]
		case time.Time:
			value = typed.UTC()
		}
		values = append(values, value)
		return "?"
	})
	statement = ledgerPartitionColumn.ReplaceAllString(statement, "`partition`")
	return ledgerTiDBExpressions.Replace(statement), values
}

func tiDBReaderFailure(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) {
		return fmt.Errorf("TiDB audit reader failed (server code %d)", mysqlError.Number)
	}
	return fmt.Errorf("TiDB audit reader operation failed (%T)", err)
}
