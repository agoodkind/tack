package audit

import (
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

func buildAuditQuery(filter coreaudit.QueryFilter) (string, []sql.NamedArg) {
	query := `SELECT org_id, event_time, event_id, seq, shard,
	             actor_id, actor_kind, action, outcome, entity_kind, entity_id,
	             context, delta, error, extra, pii_ref, prev_hash, row_hash, hash_version,
	             idempotency_key
	      FROM audit.events
	      WHERE org_id = $1
	        AND event_time >= $2 AND event_time < $3`
	args := []sql.NamedArg{
		sql.Named("", filter.OrgID),
		sql.Named("", filter.Oldest),
		sql.Named("", filter.Latest),
	}
	if filter.Action != "" {
		args = append(args, sql.Named("", filter.Action))
		query += fmt.Sprintf(" AND action = $%d", len(args))
	}

	if filter.ActorID != uuid.Nil {
		args = append(args, sql.Named("", filter.ActorID))
		query += fmt.Sprintf(" AND actor_id = $%d", len(args))
	}

	if filter.EntityID != uuid.Nil {
		args = append(args, sql.Named("", filter.EntityID))
		query += fmt.Sprintf(" AND entity_id = $%d", len(args))
	}

	if filter.RequestID != "" {
		args = append(args, sql.Named("", filter.RequestID))
		query += fmt.Sprintf(" AND context->>'request_id' = $%d", len(args))
	}

	if filter.TraceID != "" {
		args = append(args, sql.Named("", filter.TraceID))
		query += fmt.Sprintf(" AND context->>'trace_id' = $%d", len(args))
	}

	if !filter.BeforeTime.IsZero() {
		args = append(args, sql.Named("", filter.BeforeTime))
		timeParam := len(args)
		args = append(args, sql.Named("", filter.BeforeSeq))
		query += fmt.Sprintf(" AND (event_time, seq) < ($%d, $%d)", timeParam, len(args))
	}

	return appendAuditQueryOrder(query, args, filter.Limit)
}

// appendAuditQueryOrder adds ordering and a row cap for a positive limit.
// A zero limit selects every matching row for a streaming export without
// ORDER BY. The ledger indexes event_time under an actor, entity, or action,
// and hashes the primary key by (org_id, shard). An org-only filter cannot
// use these indexes for event_time order. Sorting an unbounded result would
// require the database to read every matching row before returning the first.
// The verifier instead sorts exported rows by per-shard sequence before
// checking the chain.
//
// A negative limit uses DefaultQueryPageLimit, as Reader.Query does. Only
// zero requests an unbounded scan.
func appendAuditQueryOrder(query string, args []sql.NamedArg, limit int) (string, []sql.NamedArg) {
	if limit == 0 {
		return query, args
	}

	if limit < 0 {
		limit = coreaudit.DefaultQueryPageLimit
	}

	args = append(args, sql.Named("", limit))

	return query + fmt.Sprintf(" ORDER BY event_time DESC, seq DESC LIMIT $%d", len(args)), args
}
