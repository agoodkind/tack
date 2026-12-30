package audit

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	coreaudit "goodkind.io/tack/core/audit"
)

const notarizationSignerQuery = `
	SELECT org_id, notarized_at, merkle_root, signature, signing_key, signing_host
	  FROM audit.notarizations
	 WHERE notarized_at >= $1
`

// VerifySigners reads notarizations at or after Since with the reader role.
//
// It rejects signing_key identifiers outside the set and reports their
// claimed hosts. It verifies local signatures cryptographically. Other
// allowed identifiers fail the report as unverified unless the operator
// acknowledges them. The scan does not write to the ledger.
//
//	SignerCheck{}
func (r *Reader) VerifySigners(
	ctx context.Context,
	check coreaudit.SignerCheck,
) (*coreaudit.SignerReport, error) {
	if !r.configured() {
		return nil, errReaderMissing
	}

	verifier, err := coreaudit.NewSignerVerifier(ctx, check)
	if err != nil {
		return nil, fmt.Errorf("check local signing key: %w", err)
	}

	rows, err := r.queryLedger(ctx, notarizationSignerQuery, sql.Named("", check.Since))
	if err != nil {
		slog.ErrorContext(ctx, "audit.signers.scan_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf(
			"scan audit.notarizations since %s: %w",
			check.Since.Format(time.RFC3339),
			err,
		)
	}
	defer rows.Close()

	for rows.Next() {
		var entry coreaudit.Notarization
		if err := rows.Scan(
			&entry.OrgID,
			&entry.At,
			&entry.Root,
			&entry.Signature,
			&entry.SigningKey,
			&entry.SigningHost,
		); err != nil {
			slog.ErrorContext(ctx, "audit.signers.scan_row_failed", slog.String("err", err.Error()))

			return nil, fmt.Errorf("read a notarization row: %w", err)
		}

		verifier.Observe(ctx, entry)
	}

	if err := rows.Err(); err != nil {
		slog.ErrorContext(ctx, "audit.signers.scan_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("scan audit.notarizations: %w", err)
	}

	return verifier.Report(ctx), nil
}
