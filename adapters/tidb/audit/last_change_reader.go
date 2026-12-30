package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	coreaudit "goodkind.io/tack/core/audit"

	_ "embed"

	"github.com/google/uuid"
)

// nodeHistoryPageStatement is the page query that nodeHistoryPage runs.
//
//go:embed history_sql/node_history_page.sql
var nodeHistoryPageStatement string

const nodeHistoryPageSize = 500

// ReadNodeHistory reads the rows that filter selects, newest first, and calls
// visit for each row. It reads at most the row limit of filter. An empty
// cursor starts at Latest; a cursor from an earlier NextCursor starts after
// the last row that the earlier call read.
func (r *Reader) ReadNodeHistory(
	ctx context.Context,
	filter coreaudit.NodeHistoryFilter,
	cursor string,
	visit func(coreaudit.Row) error,
) (coreaudit.NodeHistoryRead, error) {
	result := coreaudit.NodeHistoryRead{RowsRead: 0, Truncated: false, NextCursor: ""}
	if err := r.checkNodeHistoryFilter(filter); err != nil {
		return result, err
	}

	position := coreaudit.HistoryPosition{EventTime: filter.Latest, Seq: 0, EventID: uuid.Nil}
	if cursor != "" {
		resumed, err := coreaudit.UnmarshalHistoryCursor(ctx, cursor)
		if err != nil {
			return result, logAuditStorageFailure(ctx, fmt.Errorf("resume node history: %w", err))
		}

		position = resumed
	}

	rowLimit := filter.RowLimit()

	for {
		// The extra row is a probe. It separates a read of exactly rowLimit
		// rows from a truncated read, and the loop below returns at the probe
		// row before it calls visit.
		limit := min(nodeHistoryPageSize, rowLimit-result.RowsRead+1)
		rows, err := r.nodeHistoryPage(ctx, filter, position, limit)
		if err != nil {
			return result, err
		}

		for _, row := range rows {
			if result.RowsRead == rowLimit {
				result.Truncated = true
				result.NextCursor = coreaudit.MarshalHistoryCursor(position)

				return result, nil
			}

			if err := visit(row); err != nil {
				slog.ErrorContext(
					ctx,
					"audit.node_history.visit_failed",
					slog.String("event_id", row.EventID.String()),
					slog.String("err", err.Error()),
				)

				return result, fmt.Errorf(
					"read the history of node %s: row %s: %w",
					filter.NodeID,
					row.EventID,
					err,
				)
			}

			result.RowsRead++
			position = coreaudit.HistoryPosition{
				EventTime: row.EventTime,
				Seq:       row.Seq,
				EventID:   row.EventID,
			}
		}

		if len(rows) < limit {
			return result, nil
		}
	}
}

func (r *Reader) checkNodeHistoryFilter(filter coreaudit.NodeHistoryFilter) error {
	if !r.configured() {
		return errors.New("audit reader not configured")
	}

	if filter.OrgID == uuid.Nil || filter.NodeID == uuid.Nil {
		return errors.New("audit node history: org_id and node_id required")
	}

	if filter.Oldest.IsZero() || !filter.Latest.After(filter.Oldest) {
		return errors.New("audit node history: latest must be after oldest")
	}

	return nil
}

// nodeHistoryPage reads at most limit rows that precede position.
func (r *Reader) nodeHistoryPage(
	ctx context.Context,
	filter coreaudit.NodeHistoryFilter,
	position coreaudit.HistoryPosition,
	limit int,
) ([]coreaudit.Row, error) {
	rows, err := r.queryLedger(
		ctx,
		nodeHistoryPageStatement,
		sql.Named("", filter.OrgID),
		sql.Named("", filter.NodeID),
		sql.Named("", filter.NodeID.String()),
		sql.Named("", filter.Oldest),
		sql.Named("", position.EventTime),
		sql.Named("", position.Seq),
		sql.Named("", position.EventID),
		sql.Named("", limit),
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.node_history.query_failed",
			slog.String("node_id", filter.NodeID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("query the history of node %s: %w", filter.NodeID, err)
	}
	defer rows.Close()
	page := make([]coreaudit.Row, 0, limit)

	for rows.Next() {
		row, err := readAuditRow(rows.Rows)
		if err != nil {
			return nil, err
		}

		page = append(page, row)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.node_history.rows_failed",
			slog.String("node_id", filter.NodeID.String()),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read the history rows of node %s: %w", filter.NodeID, err)
	}

	return page, nil
}
