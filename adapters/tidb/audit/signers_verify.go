package audit

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	coreaudit "goodkind.io/tack/core/audit"
)

const signerPageSize = 256

// VerifySigners checks each signed checkpoint in a single TiDB snapshot.
//
// It reports unknown signers and signatures that fail verification.
// To check all checkpoints, select this window:
//
//	coreaudit.SignerWindow{All: true}
func (r *Reader) VerifySigners(
	ctx context.Context,
	check coreaudit.SignerCheck,
) (*coreaudit.SignerReport, error) {
	if !r.configured() {
		return nil, errReaderMissing
	}

	verifier, err := coreaudit.NewSignerVerifier(ctx, check)
	if err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("check local signing key: %w", err))
	}

	err = r.scanSignerPages(
		ctx,
		check.SignerWindow,
		func(page []coreaudit.Notarization) {
			for _, entry := range page {
				verifier.Observe(ctx, entry)
			}
		},
	)
	if err != nil {
		return nil, logAuditStorageFailure(ctx, fmt.Errorf("scan audit notarizations: %w", err))
	}

	return verifier.Report(ctx), nil
}

// A repeatable read fixes the set of committed rows at the start of the scan.
// A later write stays outside that snapshot even with an older timestamp.
func (r *Reader) scanSignerPages(
	ctx context.Context,
	window coreaudit.SignerWindow,
	visit func([]coreaudit.Notarization),
) error {
	if err := window.Validate(); err != nil {
		return logAuditStorageFailure(ctx, fmt.Errorf("validate signer window: %w", err))
	}

	snapshot, err := r.tidb.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return logAuditStorageFailure(
			ctx,
			fmt.Errorf("open signer snapshot: %w", tiDBReaderFailure(err)),
		)
	}

	defer func() { _ = snapshot.Rollback() }()

	var cursor signerCursor

	for {
		page, err := readSignerPage(ctx, snapshot, window, cursor)
		if err != nil {
			return err
		}

		if len(page) > 0 {
			visit(page)
		}

		if len(page) < signerPageSize {
			return tiDBReaderFailure(snapshot.Commit())
		}

		last := page[len(page)-1]
		cursor = signerCursor{at: last.At, orgID: last.OrgID}
	}
}

type signerCursor struct {
	at    time.Time
	orgID uuid.UUID
}

func readSignerPage(
	ctx context.Context,
	snapshot *sql.Tx,
	window coreaudit.SignerWindow,
	cursor signerCursor,
) ([]coreaudit.Notarization, error) {
	since := sql.NullTime{Time: window.Since.UTC(), Valid: !window.All}
	until := sql.NullTime{Time: window.Until.UTC(), Valid: !window.All}
	after := sql.NullTime{Time: cursor.at.UTC(), Valid: !cursor.at.IsZero()}
	rows, err := snapshot.QueryContext(
		ctx,
		readStatement("notarization_signers"),
		since,
		since,
		until,
		until,
		after,
		after,
		after,
		cursor.orgID[:],
		signerPageSize,
	)
	if err != nil {
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("query signer page: %w", tiDBReaderFailure(err)),
		)
	}

	defer func() { _ = rows.Close() }()

	page := make([]coreaudit.Notarization, 0, signerPageSize)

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
			return nil, logAuditStorageFailure(
				ctx,
				fmt.Errorf("read a notarization row: %w", tiDBReaderFailure(err)),
			)
		}

		page = append(page, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, logAuditStorageFailure(
			ctx,
			fmt.Errorf("read signer page: %w", tiDBReaderFailure(err)),
		)
	}

	return page, nil
}
