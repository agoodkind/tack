package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// PIIRefsForSubject lists references for subjectID within orgID.
//
// The result includes references to rows after redaction.
//
//	[]uuid.UUID{}
func (r *Redactor) PIIRefsForSubject(
	ctx context.Context,
	orgID uuid.UUID,
	subjectID uuid.UUID,
) ([]uuid.UUID, error) {
	if !r.configured() {
		return nil, errRedactorMissing
	}

	rows, err := r.querySubjectRefs(ctx, orgID, subjectID)
	if err != nil {
		slog.ErrorContext(ctx, "audit.pii.subject_refs_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf(
			"read audit.pii references for subject %s in org %s: %w",
			subjectID,
			orgID,
			err,
		)
	}
	defer rows.Close()
	refs := make([]uuid.UUID, 0)

	for rows.Next() {
		var ref uuid.UUID
		if err := rows.Scan(&ref); err != nil {
			slog.ErrorContext(
				ctx,
				"audit.pii.subject_ref_scan_failed",
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("scan audit.pii reference for subject %s: %w", subjectID, err)
		}

		refs = append(refs, ref)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(
			ctx,
			"audit.pii.subject_refs_rows_failed",
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read audit.pii reference rows for subject %s: %w", subjectID, err)
	}

	return refs, nil
}
