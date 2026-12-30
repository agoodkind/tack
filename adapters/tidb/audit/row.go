package audit

import (
	"database/sql"
	"fmt"
	"log/slog"

	coreaudit "goodkind.io/tack/core/audit"
)

// readAuditRow scans audit.events columns in the canonical ledger SELECT order.
func readAuditRow(rows *sql.Rows) (coreaudit.Row, error) {
	var row coreaudit.Row
	var outcome *string
	var contextRaw, deltaRaw, errorRaw, extraRaw []byte
	if err := rows.Scan(
		&row.OrgID,
		&row.EventTime,
		&row.EventID,
		&row.Seq,
		&row.Shard,
		&row.ActorID,
		&row.ActorKind,
		&row.Action,
		&outcome,
		&row.EntityKind,
		&row.EntityID,
		&contextRaw,
		&deltaRaw,
		&errorRaw,
		&extraRaw,
		&row.PIIRef,
		&row.PrevHash,
		&row.RowHash,
		&row.HashVersion,
		&row.IdempotencyKey,
	); err != nil {
		slog.Error("audit.row.scan_failed", slog.String("err", err.Error()))

		return row, fmt.Errorf("audit row scan: %w", err)
	}

	if err := coreaudit.UnmarshalRowPayloads(
		&row,
		contextRaw,
		deltaRaw,
		errorRaw,
		extraRaw,
	); err != nil {
		return row, fmt.Errorf("decode ledger row %s: %w", row.EventID, err)
	}

	row.Outcome = outcomeFromColumn(outcome)

	return row, nil
}
