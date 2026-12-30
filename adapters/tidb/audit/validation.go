package audit

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

// VerifyManifest checks the stored payloads against one organization's
// event.
//
// The result summarizes the parts that match the declaration.
//
//	ManifestVerification{}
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
	declaration, err := r.readDeclaration(ctx, evidenceQuery, eventID, arguments)
	if err != nil {
		return result, err
	}

	read, err := declaration.ReadEvidence(eventID)
	if err != nil {
		return result, logAuditStorageFailure(
			ctx,
			fmt.Errorf("validate manifest declaration: %w", err),
		)
	}

	rows, err := r.queryLedger(ctx, readStatement("manifest_payloads"), arguments...)
	if err != nil {
		return result, logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w %s", errCannotReadManifestPartsForEvent, eventID),
		)
	}
	defer rows.Close()
	validator := coreaudit.NewManifestValidator()

	for rows.Next() {
		part := coreaudit.ManifestPart{Index: 0, Digest: "", Payload: nil}
		if err := rows.Scan(&part.Index, &part.Digest, &part.Payload); err != nil {
			return result, logAuditStorageFailure(
				ctx,
				fmt.Errorf("%w %s", errCannotDecodeAManifestPartForEvent, eventID),
			)
		}

		if violation := validator.Add(part, true); violation != "" {
			return result, logAuditStorageFailure(
				ctx,
				fmt.Errorf("%w %s %s", errEvent, eventID, violation),
			)
		}
	}

	if err := rows.Err(); err != nil {
		return result, logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w %s", errCannotReadManifestPartsForEvent, eventID),
		)
	}

	if violation := validator.Finish(read, true); violation != "" {
		return result, logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w %s %s", errEvent, eventID, violation),
		)
	}

	return validator.Verification(read), nil
}

func (r *Reader) readDeclaration(
	ctx context.Context,
	evidenceQuery string,
	eventID uuid.UUID,
	arguments []sql.NamedArg,
) (coreaudit.ManifestDeclaration, error) {
	var declaration coreaudit.ManifestDeclaration
	rows, err := r.queryLedger(ctx, evidenceQuery, arguments...)
	if err != nil {
		return declaration, logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w %s", errCannotReadManifestEvidenceForEvent, eventID),
		)
	}

	if !rows.Next() {
		rows.Close()
		if rows.Err() != nil {
			return declaration, logAuditStorageFailure(
				ctx,
				fmt.Errorf("%w %s", errCannotReadManifestEvidenceForEvent, eventID),
			)
		}

		return declaration, logAuditStorageFailure(
			ctx,
			fmt.Errorf("event %s %w", eventID, errWasNotFoundInTheRequestedOrganization),
		)
	}

	if err := rows.Scan(
		&declaration.Raw,
		&declaration.Format,
		&declaration.Class,
		&declaration.Phase,
		&declaration.Outcome,
	); err != nil {
		rows.Close()

		return declaration, logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w %s", errCannotDecodeManifestEvidenceForEvent, eventID),
		)
	}

	if rows.Next() {
		rows.Close()

		return declaration, logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"event %s %w",
				eventID,
				errHasMultipleDeclarationsInTheRequestedOrganization,
			),
		)
	}

	err = rows.Err()
	rows.Close()
	if err != nil {
		return declaration, logAuditStorageFailure(
			ctx,
			fmt.Errorf("%w %s", errCannotReadManifestEvidenceForEvent, eventID),
		)
	}

	return declaration, nil
}
