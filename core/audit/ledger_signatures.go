package audit

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// Notarization contains a signed Merkle root and its claimed signer.
type Notarization struct {
	OrgID       uuid.UUID
	At          time.Time
	Root        []byte
	Signature   []byte
	SigningKey  string
	SigningHost string
}

// SignerVerifier checks a sequence of notarizations against one signer set.
type SignerVerifier struct {
	check   SignerCheck
	report  SignerReport
	unknown map[string]*UnknownSigner
}

// NewSignerVerifier checks the local public key before scanning the ledger.
//
// The signer set must include the local key identifier.
//
// Example of a check that lacks a public key:
//
//	SignerCheck{LocalPub: nil}
func NewSignerVerifier(ctx context.Context, check SignerCheck) (*SignerVerifier, error) {
	localSigner, err := verifiedLocalSigner(ctx, check)
	if err != nil {
		return nil, err
	}

	var verifier SignerVerifier
	verifier.check = check
	verifier.unknown = make(map[string]*UnknownSigner)
	verifier.report.SignerWindow = check.SignerWindow
	verifier.report.SignerSet = check.Set.Identifiers()
	verifier.report.LocalSigner = localSigner
	verifier.report.UnverifiedAcknowledged = check.AcknowledgeUnverified

	return &verifier, nil
}

// Observe checks the signer and verifies local signatures.
//
// The report counts allowed remote signers separately from local signers.
//
// Example of a claim from a remote signer:
//
//	Notarization{SigningHost: "replica", SigningKey: "unknown"}
func (v *SignerVerifier) Observe(ctx context.Context, entry Notarization) {
	report := &v.report
	report.RowsScanned++
	if !v.check.Set.Allows(entry.SigningKey) {
		report.RejectedUnknownSigner++
		noteUnknownSigner(v.unknown, entry.SigningKey, entry.SigningHost, entry.At)

		return
	}

	report.Accepted++
	if entry.SigningKey != report.LocalSigner {
		report.AllowedUnverifiedHere++

		return
	}

	if ed25519.Verify(v.check.LocalPub, entry.Root, entry.Signature) {
		report.SignatureVerified++

		return
	}

	report.SignatureFailed++
	slog.ErrorContext(
		ctx,
		"audit.signers.signature_failed",
		slog.String("org_id", entry.OrgID.String()),
		slog.Time("notarized_at", entry.At),
		slog.String("signing_key", entry.SigningKey),
		slog.String("signing_host", entry.SigningHost),
		slog.String("err", "the signature does not verify under the local key"),
	)
}

// Report summarizes the ledger scan.
//
// Each unknown signer appears once with all its claimed hosts.
//
// Example counts:
//
//	SignerReport{RowsScanned: 1, RejectedUnknownSigner: 1}
func (v *SignerVerifier) Report(ctx context.Context) *SignerReport {
	v.report.UnknownSigners = summarizeUnknownSigners(ctx, v.unknown)

	return &v.report
}
