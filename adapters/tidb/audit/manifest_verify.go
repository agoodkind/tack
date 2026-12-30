package audit

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

// VerifyManifest checks the stored payloads against one organization's event.
func (r *Reader) VerifyManifest(
	ctx context.Context,
	orgID uuid.UUID,
	eventID uuid.UUID,
) (coreaudit.ManifestVerification, error) {
	var result coreaudit.ManifestVerification
	evidenceQuery := readStatement("manifest_evidence")
	if r != nil && r.tidb != nil {
		evidenceQuery = readStatement("tidb_manifest_evidence")
	}

	arguments := []sql.NamedArg{
		sql.Named("", orgID),
		sql.Named("", eventID),
		sql.Named("", coreaudit.EventPartMaxBytes+1),
	}
	rows, err := r.queryLedger(ctx, evidenceQuery, arguments...)
	if err != nil {
		return result, fmt.Errorf("cannot read manifest evidence for event %s", eventID)
	}

	var declaration coreaudit.ManifestDeclaration
	if !rows.Next() {
		rows.Close()
		if rows.Err() != nil {
			return result, fmt.Errorf("cannot read manifest evidence for event %s", eventID)
		}

		return result, fmt.Errorf("event %s was not found in the requested organization", eventID)
	}

	if err := rows.Scan(
		&declaration.Raw,
		&declaration.Format,
		&declaration.Class,
		&declaration.Phase,
		&declaration.Outcome,
	); err != nil {
		rows.Close()
		return result, fmt.Errorf("cannot decode manifest evidence for event %s", eventID)
	}

	if rows.Next() {
		rows.Close()

		return result, fmt.Errorf(
			"event %s has multiple declarations in the requested organization",
			eventID,
		)
	}

	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, fmt.Errorf("cannot read manifest evidence for event %s", eventID)
	}

	read, err := declaration.ReadEvidence(eventID)
	if err != nil {
		return result, logAuditStorageFailure(
			ctx,
			fmt.Errorf("validate manifest declaration: %w", err),
		)
	}

	rows, err = r.queryLedger(ctx, readStatement("manifest_payloads"), arguments...)
	if err != nil {
		return result, fmt.Errorf("cannot read manifest parts for event %s", eventID)
	}
	defer rows.Close()
	validator := coreaudit.NewManifestValidator()

	for rows.Next() {
		part := coreaudit.ManifestPart{Index: 0, Digest: "", Payload: nil}
		if err := rows.Scan(&part.Index, &part.Digest, &part.Payload); err != nil {
			return result, fmt.Errorf("cannot decode a manifest part for event %s", eventID)
		}

		if violation := validator.Add(part, true); violation != "" {
			return result, fmt.Errorf("event %s %s", eventID, violation)
		}
	}

	if err := rows.Err(); err != nil {
		return result, fmt.Errorf("cannot read manifest parts for event %s", eventID)
	}

	if violation := validator.Finish(read, true); violation != "" {
		return result, fmt.Errorf("event %s %s", eventID, violation)
	}

	return validator.Verification(read), nil
}
