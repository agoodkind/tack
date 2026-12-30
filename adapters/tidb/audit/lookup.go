package audit

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
)

// ReadEventByRequest finds one organization's read event for a request.
//
// The request identifier selects the event within the organization.
//
//	"req-42"
func (r *Reader) ReadEventByRequest(
	ctx context.Context,
	orgID uuid.UUID,
	requestID string,
	oldest time.Time,
	latest time.Time,
) (uuid.UUID, error) {
	if orgID == uuid.Nil || requestID == "" || oldest.IsZero() || latest.IsZero() {
		return uuid.Nil, errReadEventLookupRequiresAnOrganizationRequest
	}

	rows, err := r.queryLedger(
		ctx,
		readStatement("manifest_request_event"),
		sql.Named("", orgID),
		sql.Named("", oldest),
		sql.Named("", latest),
		sql.Named("", requestID),
	)
	if err != nil {
		return uuid.Nil, errCannotFindTheReadEventForTheRequestedOrganization
	}
	defer rows.Close()
	if !rows.Next() {
		if rows.Err() != nil {
			return uuid.Nil, errCannotFindTheReadEventForTheRequestedOrganization
		}

		return uuid.Nil, nil
	}

	var eventID uuid.UUID
	if err := rows.Scan(&eventID); err != nil {
		return uuid.Nil, errCannotDecodeTheReadEventIdentity
	}

	if rows.Next() {
		return uuid.Nil, errMultipleReadEventsMatchTheRequestedOrganization
	}

	if err := rows.Err(); err != nil {
		return uuid.Nil, errCannotFindTheReadEventForTheRequestedOrganization
	}

	return eventID, nil
}
