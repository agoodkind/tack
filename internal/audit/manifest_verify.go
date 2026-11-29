package audit

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

// ManifestVerification contains safe metadata from a verified read manifest.
type ManifestVerification struct {
	DeclaredCount    uint64 `json:"declared_count"`
	IdentityCount    uint64 `json:"identity_count"`
	DeclaredParts    uint32 `json:"declared_parts"`
	PartCount        uint32 `json:"part_count"`
	DeclaredDigest   string `json:"declared_digest"`
	RecomputedDigest string `json:"recomputed_digest"`
	PayloadVerified  bool   `json:"payload_verified"`
}

// VerifyManifest checks the stored payloads against one organization's event.
func (r *Reader) VerifyManifest(
	ctx context.Context,
	orgID uuid.UUID,
	eventID uuid.UUID,
) (ManifestVerification, error) {
	var result ManifestVerification
	evidenceQuery := readStatement("manifest_evidence")
	if r != nil && r.tidb != nil {
		evidenceQuery = readStatement("tidb_manifest_evidence")
	}

	rows, err := r.queryLedger(
		ctx,
		evidenceQuery,
		sql.Named("", orgID),
		sql.Named("", eventID),
		sql.Named("", EventPartMaxBytes+1),
	)
	if err != nil {
		return result, fmt.Errorf("cannot read manifest evidence for event %s", eventID)
	}

	var declaration manifestDeclaration
	if !rows.Next() {
		rows.Close()
		if rows.Err() != nil {
			return result, fmt.Errorf("cannot read manifest evidence for event %s", eventID)
		}

		return result, fmt.Errorf("event %s was not found in the requested organization", eventID)
	}

	if err := rows.Scan(
		&declaration.raw,
		&declaration.format,
		&declaration.class,
		&declaration.phase,
		&declaration.outcome,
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

	read, err := declaration.readEvidence(eventID)
	if err != nil {
		return result, err
	}

	rows, err = r.queryLedger(
		ctx,
		readStatement("manifest_payloads"),
		sql.Named("", orgID),
		sql.Named("", eventID),
		sql.Named("", EventPartMaxBytes+1),
	)
	if err != nil {
		return result, fmt.Errorf("cannot read manifest parts for event %s", eventID)
	}
	defer rows.Close()
	validator := newManifestValidator()

	for rows.Next() {
		part := ManifestPart{Index: 0, Digest: "", Payload: nil}
		if err := rows.Scan(&part.Index, &part.Digest, &part.Payload); err != nil {
			return result, fmt.Errorf("cannot decode a manifest part for event %s", eventID)
		}

		if violation := validator.add(part, true); violation != "" {
			return result, fmt.Errorf("event %s %s", eventID, violation)
		}
	}

	if err := rows.Err(); err != nil {
		return result, fmt.Errorf("cannot read manifest parts for event %s", eventID)
	}

	if violation := validator.finish(read, true); violation != "" {
		return result, fmt.Errorf("event %s %s", eventID, violation)
	}

	return ManifestVerification{
		DeclaredCount:    read.Count,
		IdentityCount:    validator.identities,
		DeclaredParts:    read.ManifestParts,
		PartCount:        validator.parts,
		DeclaredDigest:   read.ManifestSHA256,
		RecomputedDigest: hex.EncodeToString(validator.root.Sum(nil)),
		PayloadVerified:  true,
	}, nil
}
