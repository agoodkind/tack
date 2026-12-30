package audit

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

// VerbPresence reads each verb's row count and newest event_time in orgID.
//
// It preserves requested order and reports Rows 0 when the ledger does not
// contain a requested verb.
//
//	[]string{"issue.created"}
func (r *Reader) VerbPresence(
	ctx context.Context,
	orgID uuid.UUID,
	verbs []string,
) ([]coreaudit.VerbPresence, error) {
	if !r.configured() {
		return nil, errAuditReaderNotConfigured
	}

	if len(verbs) == 0 {
		return []coreaudit.VerbPresence{}, nil
	}

	const firstVerbParameter = 2
	args := []sql.NamedArg{sql.Named("", orgID)}
	parameters := make([]string, len(verbs))

	for index, verb := range verbs {
		parameters[index] = fmt.Sprintf("$%d", index+firstVerbParameter)
		args = append(args, sql.Named("", verb))
	}

	query := `SELECT action, count(event_id), max(event_time)
		FROM audit.events WHERE org_id = $1 AND action IN (` +
		strings.Join(parameters, ", ") + ") GROUP BY action"
	rows, err := r.queryLedger(ctx, query, args...)
	if err != nil {
		slog.ErrorContext(ctx, "audit.verb_presence.query_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("read the presence of %d verbs: %w", len(verbs), err)
	}
	defer rows.Close()
	found := map[string]coreaudit.VerbPresence{}

	for rows.Next() {
		var presence coreaudit.VerbPresence
		if err := rows.Scan(&presence.Verb, &presence.Rows, &presence.Latest); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.verb_presence.scan_failed",
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("scan a verb presence row: %w", err)
		}

		found[presence.Verb] = presence
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(ctx, "audit.verb_presence.rows_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("read the verb presence rows: %w", err)
	}

	result := make([]coreaudit.VerbPresence, 0, len(verbs))
	for _, verb := range verbs {
		presence, ok := found[verb]
		if !ok {
			presence = coreaudit.VerbPresence{Verb: verb, Rows: 0, Latest: nil}
		}

		result = append(result, presence)
	}

	return result, nil
}
