package audit

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

type stubTiDBVerifyState struct {
	heads         []stubTiDBHeadRow
	chains        map[auditChainKey][]coreaudit.Row
	totalEvents   int64
	queriedKeys   []auditChainKey
	openRows      int
	overlapErrors int
	txIsolation   sql.IsolationLevel
	committed     bool
	rolledBack    bool
}

type stubTiDBHeadRow struct {
	key  auditChainKey
	head coreaudit.ChainHead
}

func openStubTiDBVerifyDB(t *testing.T, state *stubTiDBVerifyState) *sql.DB {
	t.Helper()

	database := sql.OpenDB(stubTiDBVerifyConnector{state: state})
	t.Cleanup(func() { _ = database.Close() })

	return database
}

func buildTestAuditChain(
	t *testing.T,
	orgID uuid.UUID,
	shard int16,
	count int,
) ([]coreaudit.Row, coreaudit.ChainHead) {
	t.Helper()

	rows := make([]coreaudit.Row, 0, count)
	var prevHash []byte
	baseTime := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

	for index := range count {
		seq := int64(index + 1)
		row := coreaudit.Row{
			OrgID:          orgID,
			EventTime:      baseTime.Add(time.Duration(index) * time.Second),
			EventID:        uuid.Must(uuid.NewV7()),
			Seq:            seq,
			Shard:          shard,
			ActorID:        uuid.Must(uuid.NewV7()),
			ActorKind:      1,
			Action:         "auth.token_used",
			Outcome:        coreaudit.OutcomeOK,
			EntityKind:     "",
			EntityID:       uuid.Nil,
			Context:        coreaudit.EventContext{OrgID: orgID, Source: coreaudit.SourceMCP},
			Delta:          nil,
			Error:          nil,
			Extra:          nil,
			PIIRef:         nil,
			PrevHash:       prevHash,
			RowHash:        nil,
			HashVersion:    coreaudit.AuditHashVersion3,
			IdempotencyKey: fmt.Sprintf("idem-%s-%d-%d", orgID, shard, seq),
			ManifestParts:  nil,
		}

		hash, err := coreaudit.ComputeRowHash(row)
		if err != nil {
			t.Fatalf("compute row hash: %v", err)
		}

		row.RowHash = hash
		prevHash = hash
		rows = append(rows, row)
	}

	var head coreaudit.ChainHead
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		head = coreaudit.ChainHead{Shard: shard, Seq: last.Seq, Hash: last.RowHash}
	}

	return rows, head
}

type stubTiDBVerifyConnector struct {
	state *stubTiDBVerifyState
}

func (c stubTiDBVerifyConnector) Connect(context.Context) (driver.Conn, error) {
	return &stubTiDBVerifyConn{state: c.state}, nil
}

func (stubTiDBVerifyConnector) Driver() driver.Driver { return stubTiDBVerifyDriver{} }

type stubTiDBVerifyDriver struct{}

func (stubTiDBVerifyDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("stubTiDBVerifyDriver.Open is not supported")
}

type stubTiDBVerifyConn struct {
	state *stubTiDBVerifyState
}

func (*stubTiDBVerifyConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("stubTiDBVerifyConn.Prepare is not supported")
}

func (*stubTiDBVerifyConn) Close() error { return nil }

func (*stubTiDBVerifyConn) Begin() (driver.Tx, error) {
	return nil, errors.New("stubTiDBVerifyConn.Begin is not supported")
}

func (c *stubTiDBVerifyConn) BeginTx(
	_ context.Context,
	opts driver.TxOptions,
) (driver.Tx, error) {
	c.state.txIsolation = sql.IsolationLevel(opts.Isolation)

	return &stubTiDBVerifyTx{state: c.state}, nil
}

func (c *stubTiDBVerifyConn) QueryContext(
	_ context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	if c.state.openRows > 0 {
		c.state.overlapErrors++
	}

	switch {
	case strings.Contains(query, "FROM audit.chain_heads"):
		return c.openHeadRows(), nil
	case strings.Contains(query, "SELECT COUNT(*) FROM audit.events"):
		return c.openRowsSet(
			[]string{"count"},
			[][]driver.Value{{c.state.totalEvents}},
		), nil
	case strings.Contains(query, "WHERE org_id = ? AND shard = ?"):
		return c.openChainRows(args)
	default:
		return nil, fmt.Errorf("unexpected query: %s", query)
	}
}

func (c *stubTiDBVerifyConn) openHeadRows() driver.Rows {
	values := make([][]driver.Value, 0, len(c.state.heads))
	for _, entry := range c.state.heads {
		orgBytes := make([]byte, len(entry.key.organization))
		copy(orgBytes, entry.key.organization[:])
		values = append(
			values,
			[]driver.Value{
				orgBytes,
				int64(entry.head.Shard),
				entry.head.Seq,
				entry.head.Hash,
			},
		)
	}

	return c.openRowsSet([]string{"org_id", "shard", "last_seq", "last_hash"}, values)
}

func (c *stubTiDBVerifyConn) openChainRows(args []driver.NamedValue) (driver.Rows, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("expected 2 chain query args, got %d", len(args))
	}

	orgBytes, ok := args[0].Value.([]byte)
	if !ok || len(orgBytes) != 16 {
		return nil, fmt.Errorf(
			"expected 16-byte []byte org_id arg, got %T (%v)",
			args[0].Value,
			args[0].Value,
		)
	}

	shardValue, ok := args[1].Value.(int64)
	if !ok {
		return nil, fmt.Errorf("expected int64 shard arg, got %T", args[1].Value)
	}

	var orgID uuid.UUID
	copy(orgID[:], orgBytes)
	key := auditChainKey{organization: orgID, shard: int16(shardValue)}
	c.state.queriedKeys = append(c.state.queriedKeys, key)

	chain := c.state.chains[key]

	values := make([][]driver.Value, 0, len(chain))
	for _, row := range chain {
		encoded, err := encodeAuditRowValues(row)
		if err != nil {
			return nil, err
		}

		values = append(values, encoded)
	}

	columns := []string{
		"org_id",
		"event_time",
		"event_id",
		"seq",
		"shard",
		"actor_id",
		"actor_kind",
		"action",
		"outcome",
		"entity_kind",
		"entity_id",
		"context",
		"delta",
		"error",
		"extra",
		"pii_ref",
		"prev_hash",
		"row_hash",
		"hash_version",
		"idempotency_key",
	}

	return c.openRowsSet(columns, values), nil
}

func encodeAuditRowValues(row coreaudit.Row) ([]driver.Value, error) {
	contextBytes, err := json.Marshal(row.Context)
	if err != nil {
		return nil, err
	}

	orgBytes := append([]byte(nil), row.OrgID[:]...)
	eventBytes := append([]byte(nil), row.EventID[:]...)
	actorBytes := append([]byte(nil), row.ActorID[:]...)
	entityBytes := append([]byte(nil), row.EntityID[:]...)

	var piiRef driver.Value
	if row.PIIRef != nil {
		piiRef = append([]byte(nil), row.PIIRef[:]...)
	}

	return []driver.Value{
		orgBytes,
		row.EventTime,
		eventBytes,
		row.Seq,
		int64(row.Shard),
		actorBytes,
		int64(row.ActorKind),
		row.Action,
		string(row.Outcome),
		row.EntityKind,
		entityBytes,
		contextBytes,
		nil,
		nil,
		[]byte(row.Extra),
		piiRef,
		row.PrevHash,
		row.RowHash,
		int64(row.HashVersion),
		row.IdempotencyKey,
	}, nil
}

func (c *stubTiDBVerifyConn) openRowsSet(
	columns []string,
	rows [][]driver.Value,
) driver.Rows {
	c.state.openRows++

	return &stubTiDBVerifyRows{
		state:   c.state,
		columns: columns,
		rows:    rows,
		index:   0,
		closed:  false,
	}
}

type stubTiDBVerifyTx struct {
	state *stubTiDBVerifyState
}

func (tx *stubTiDBVerifyTx) Commit() error {
	tx.state.committed = true

	return nil
}

func (tx *stubTiDBVerifyTx) Rollback() error {
	tx.state.rolledBack = true

	return nil
}

type stubTiDBVerifyRows struct {
	state   *stubTiDBVerifyState
	columns []string
	rows    [][]driver.Value
	index   int
	closed  bool
}

func (r *stubTiDBVerifyRows) Columns() []string { return r.columns }

func (r *stubTiDBVerifyRows) Close() error {
	if !r.closed {
		r.closed = true
		r.state.openRows--
	}

	return nil
}

func (r *stubTiDBVerifyRows) Next(dest []driver.Value) error {
	if r.index >= len(r.rows) {
		return io.EOF
	}

	copy(dest, r.rows[r.index])
	r.index++

	return nil
}
