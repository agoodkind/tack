package audit

import (
	"crypto/ed25519"
	"database/sql"
	_ "embed"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	coreaudit "goodkind.io/tack/core/audit"
)

//go:embed testdata/insert_checkpoint.sql
var insertCheckpoint string

func TestSignerSnapshotAcrossPages(t *testing.T) {
	ctx := t.Context()
	dsn := tidbtest.Engine.StartEmptyTiDB(t)
	requireTiDBSuccess(t, tidbtest.Engine.Migrate(ctx, dsn))
	pool := tidbtest.Engine.TiDBPool(t, dsn)
	reader, err := NewTiDBReader(ctx, pool)
	requireTiDBSuccess(t, err)

	public, private, err := ed25519.GenerateKey(nil)
	requireTiDBSuccess(t, err)
	keyID := coreaudit.KeyIdentifier(public)
	set, err := coreaudit.ParseSignerSet(keyID)
	requireTiDBSuccess(t, err)
	root := make([]byte, 32)
	signature := ed25519.Sign(private, root)
	insert := func(tx *sql.Tx, orgID uuid.UUID, at time.Time) {
		t.Helper()
		_, err := tx.ExecContext(ctx, insertCheckpoint, orgID[:], at, root, signature, keyID)
		requireTiDBSuccess(t, err)
	}

	// Both page boundaries split a timestamp shared by many organizations.
	start := time.Date(2026, 1, 1, 0, 0, 0, 123000, time.UTC)
	end := start.Add(time.Second)
	tx, err := pool.BeginTx(ctx, nil)
	requireTiDBSuccess(t, err)
	defer func() { _ = tx.Rollback() }()
	var expected []uuid.UUID

	for i := range 2*signerPageSize + 1 {
		var orgID uuid.UUID
		binary.BigEndian.PutUint64(orgID[8:], uint64(i+1))
		expected = append(expected, orgID)
		at := start
		if i > signerPageSize {
			at = end
		}

		insert(tx, orgID, at)
	}

	requireTiDBSuccess(t, tx.Commit())

	var pages []int
	var seen []uuid.UUID
	var check coreaudit.SignerCheck
	check.Set, check.LocalPub, check.All = set, public, true
	err = reader.scanSignerPages(
		ctx,
		check.SignerWindow,
		func(page []coreaudit.Notarization) {
			pages = append(pages, len(page))
			for _, entry := range page {
				seen = append(seen, entry.OrgID)
			}

			if len(pages) == 1 {
				// Commit on another connection before the reader requests page two.
				writer, err := pool.BeginTx(ctx, nil)
				requireTiDBSuccess(t, err)
				defer func() { _ = writer.Rollback() }()
				insert(writer, uuid.New(), start.Add(time.Microsecond))
				insert(writer, uuid.New(), end.Add(time.Second))
				requireTiDBSuccess(t, writer.Commit())
			}
		},
	)
	requireTiDBSuccess(t, err)
	if !slices.Equal(pages, []int{signerPageSize, signerPageSize, 1}) ||
		!slices.Equal(seen, expected) {
		t.Fatalf(
			"snapshot returned %v rows per page, want each original checkpoint once in order",
			pages,
		)
	}

	// A new snapshot must include both writes. The time range includes only
	// the backdated insert and the original checkpoints at start.
	for _, test := range []struct {
		window coreaudit.SignerWindow
		want   int
	}{
		{check.SignerWindow, len(expected) + 2},
		{coreaudit.SignerWindow{Since: start, Until: end}, signerPageSize + 2},
	} {
		check.SignerWindow = test.window
		report, err := reader.VerifySigners(ctx, check)
		requireTiDBSuccess(t, err)
		requireTiDBSuccess(t, report.Err())
		if report.RowsScanned != test.want || report.SignatureVerified != test.want {
			t.Fatalf(
				"scanned %d and verified %d, want %d",
				report.RowsScanned,
				report.SignatureVerified,
				test.want,
			)
		}
	}
}
