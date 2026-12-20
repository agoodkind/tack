package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
)

var (
	errTiDBReaderPool = errors.New("TiDB audit reader requires a SQL pool")
	errReaderMissing  = errors.New("audit reader not configured")
	errTiDBReader     = errors.New("TiDB audit reader operation failed")
)

// NewTiDBReader opens the ledger with a TiDB reader pool.
//
// Reader.Close closes the supplied pool after successful initialization.
// Callers must close the pool themselves if the startup ping fails.
//
//	reader, err := NewTiDBReader(ctx, readerPool)
//	if err != nil {
//		_ = readerPool.Close()
//		return err
//	}
//	defer reader.Close()
func NewTiDBReader(ctx context.Context, pool *sql.DB) (*Reader, error) {
	if pool == nil {
		return nil, errTiDBReaderPool
	}

	if err := pool.PingContext(ctx); err != nil {
		return nil, tiDBReaderFailure(err)
	}

	return &Reader{tidb: pool}, nil
}

type ledgerRows struct {
	*sql.Rows
}

func (rows *ledgerRows) Close() {
	_ = rows.Rows.Close()
}

func (rows *ledgerRows) Err() error {
	return tiDBReaderFailure(rows.Rows.Err())
}

func (r *Reader) configured() bool {
	return r != nil && r.tidb != nil
}

func (r *Reader) queryLedger(
	ctx context.Context,
	query string,
	arguments ...sql.NamedArg,
) (*ledgerRows, error) {
	if !r.configured() {
		return nil, errReaderMissing
	}

	query, arguments = bindTiDBLedgerQuery(query, arguments)

	values := make([]any, len(arguments))
	for index, value := range arguments {
		values[index] = value.Value
	}

	rows, err := r.tidb.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, tiDBReaderFailure(err)
	}

	if err := rows.Err(); err != nil {
		defer func() { _ = rows.Close() }()

		return nil, tiDBReaderFailure(err)
	}

	return &ledgerRows{Rows: rows}, nil
}

var (
	ledgerParameter   = regexp.MustCompile(`\$([1-9][0-9]*)`)
	ledgerLineComment = regexp.MustCompile(`(?m)^[\t ]*--.*$`)
)

var ledgerTiDBExpressions = strings.NewReplacer(
	"context->>'request_id'",
	"BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.request_id'))",
	"context->>'trace_id'",
	"BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.trace_id'))",
	"context->>'operation_class'",
	"BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.operation_class'))",
	"context->>'phase'",
	"BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.phase'))",
	"context->'target'->>'node_type'",
	"BINARY JSON_UNQUOTE(JSON_EXTRACT(CONVERT(context USING utf8mb4), '$.target.node_type'))",
	"context->'target'->>'kind' = 'relationship'",
	"relationship_source IS NOT NULL",
	"context->'target'->>'source_id' = ?",
	"relationship_source = UNHEX(REPLACE(?, '-', ''))",
	"context->'target'->>'source_id' <> ?",
	"relationship_source <> UNHEX(REPLACE(?, '-', ''))",
	"context->'target'->>'target_id' = ?",
	"relationship_target = UNHEX(REPLACE(?, '-', ''))",
	`"offset"`,
	"`offset`",
)

var ledgerPartitionColumn = regexp.MustCompile(`\bpartition\b`)

// bindTiDBLedgerQuery binds placeholders from internal ledger queries in
// statement order. PostgreSQL can reuse or reorder a numbered argument.
func bindTiDBLedgerQuery(query string, arguments []sql.NamedArg) (string, []sql.NamedArg) {
	values := make([]sql.NamedArg, 0, len(arguments))
	statement := ledgerParameter.ReplaceAllStringFunc(
		ledgerLineComment.ReplaceAllString(query, ""),
		func(reference string) string {
			position, _ := strconv.Atoi(reference[1:])
			value := arguments[position-1]
			switch typed := value.Value.(type) {
			case uuid.UUID:
				value.Value = typed[:]
			case time.Time:
				value.Value = typed.UTC()
			}

			values = append(values, value)

			return "?"
		},
	)
	statement = ledgerPartitionColumn.ReplaceAllString(statement, "`partition`")

	return ledgerTiDBExpressions.Replace(statement), values
}

func tiDBReaderFailure(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	if mysqlError, ok := errors.AsType[*mysql.MySQLError](err); ok {
		slog.Error(
			"audit.reader.tidb_failed",
			slog.Any("err", errTiDBReader),
			slog.Int("server_code", int(mysqlError.Number)),
		)

		return fmt.Errorf("%w (server code %d)", errTiDBReader, mysqlError.Number)
	}

	slog.Error("audit.reader.tidb_failed", slog.String("err", fmt.Sprintf("%T", err)))

	return fmt.Errorf("%w (%T)", errTiDBReader, err)
}
