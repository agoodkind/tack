package audit

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

//go:embed history_sql/search_session_header_deletes.sql
var searchSessionHeaderDeletesSQL string

// SearchSessionHeaderDeletes counts ledger rows in orgID that record a
// completed delete of the header record for sessionID. Each counted row
// has the search.session_delete action, completed outcome, change phase,
// and search_session target type. The count excludes failed or incomplete
// cleanup results and replay or visited removals. The function returns the
// count without row contents.
func (r *Reader) SearchSessionHeaderDeletes(
	ctx context.Context,
	orgID uuid.UUID,
	sessionID uuid.UUID,
) (int64, error) {
	if !r.configured() {
		return 0, errors.New("audit reader not configured")
	}

	count, err := r.countSearchSessionHeaderDeletes(ctx, orgID, sessionID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.search_session_header_deletes.query_failed",
			slog.String("session_id", sessionID.String()),
			slog.String("err", err.Error()),
		)

		return 0, fmt.Errorf("count the header deletes of search session %s: %w", sessionID, err)
	}

	return count, nil
}

func (r *Reader) countSearchSessionHeaderDeletes(ctx context.Context, orgID, sessionID uuid.UUID) (int64, error) {
	rows, err := r.queryLedger(ctx, searchSessionHeaderDeletesSQL, orgID, TargetKindResource, sessionID,
		string(VerbSearchSessionDelete), string(OutcomeCompleted), string(PhaseChange), TargetSearchSession,
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, errors.New("audit session header count did not return a row")
	}

	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, fmt.Errorf("scan search session header count: %w", err)
	}
	return count, nil
}
