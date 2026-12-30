package audit

import (
	"context"
	"fmt"
	"log/slog"

	coreaudit "goodkind.io/tack/core/audit"
)

// QueryPage runs Query with a limit in [1, MaxQueryPageLimit] and a cursor
// containing the last event time and sequence.
//
// An empty cursor starts at the newest row.
//
// Example:
//
//	Page{Rows: nil, NextCursor: ""}
func (r *Reader) QueryPage(
	ctx context.Context,
	filter coreaudit.QueryFilter,
	cursor string,
) (coreaudit.Page, error) {
	if filter.Limit <= 0 {
		filter.Limit = coreaudit.DefaultQueryPageLimit
	}

	if filter.Limit > coreaudit.MaxQueryPageLimit {
		filter.Limit = coreaudit.MaxQueryPageLimit
	}

	if cursor != "" {
		beforeTime, beforeSeq, err := coreaudit.UnmarshalQueryCursor(ctx, cursor)
		if err != nil {
			slog.ErrorContext(ctx, "audit.query_page.bad_cursor", slog.String("err", err.Error()))

			return coreaudit.Page{}, fmt.Errorf("audit query cursor: %w", err)
		}

		filter.BeforeTime = beforeTime
		filter.BeforeSeq = beforeSeq
	}

	rows, err := r.Query(ctx, filter)
	if err != nil {
		return coreaudit.Page{}, err
	}

	page := coreaudit.Page{Rows: rows, NextCursor: ""}
	if len(rows) == filter.Limit {
		last := rows[len(rows)-1]
		page.NextCursor = coreaudit.MarshalQueryCursor(last.EventTime, last.Seq)
	}

	return page, nil
}
