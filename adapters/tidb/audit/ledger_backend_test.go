package audit

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	coreaudit "goodkind.io/tack/core/audit"
)

func verifyTiDBReader(t *testing.T, pool *sql.DB, event coreaudit.Event) {
	t.Helper()
	ctx := t.Context()
	reader, err := NewTiDBReader(ctx, pool)
	requireTiDBSuccess(t, err)

	row, err := reader.GetByID(ctx, event.EventID)
	requireTiDBSuccess(t, err)
	if row.OrgID != event.Context.OrgID || row.Context.RequestID != event.Context.RequestID {
		t.Fatalf(
			"TiDB returned org %s request %q for event %s",
			row.OrgID,
			row.Context.RequestID,
			row.EventID,
		)
	}

	var filter coreaudit.QueryFilter
	filter.OrgID = event.Context.OrgID
	filter.Oldest = event.OccurredAt.Add(-time.Second)
	filter.Latest = event.OccurredAt.Add(time.Second)
	filter.RequestID = event.Context.RequestID
	filter.TraceID = event.Context.TraceID
	filter.Limit = 1
	page, err := reader.QueryPage(ctx, filter, "")
	requireTiDBSuccess(t, err)
	remaining, err := reader.QueryPage(ctx, filter, page.NextCursor)
	requireTiDBSuccess(t, err)
	if len(page.Rows) != 1 || len(remaining.Rows) != 1 ||
		remaining.Rows[0].EventID != event.EventID {
		t.Fatalf(
			"TiDB query pages returned %d and %d rows, want the two ledger rows",
			len(page.Rows),
			len(remaining.Rows),
		)
	}

	filter.Limit = 0
	count := 0
	err = reader.StreamQuery(
		ctx,
		filter,
		func(coreaudit.Row) error {
			count++

			return nil
		},
	)
	requireTiDBSuccess(t, err)
	if count != 2 {
		t.Fatalf("TiDB stream returned %d rows, want 2", count)
	}

	history, err := reader.ReadNodeHistory(
		ctx,
		coreaudit.NodeHistoryFilter{
			OrgID:  event.Context.OrgID,
			NodeID: event.Entity.ID,
			Oldest: filter.Oldest,
			Latest: filter.Latest,
		},
		"",
		func(coreaudit.Row) error { return nil },
	)
	requireTiDBSuccess(t, err)
	if history.RowsRead != 2 {
		t.Fatalf("TiDB node history returned %d rows, want 2", history.RowsRead)
	}

	parts, err := reader.ManifestParts(ctx, event.Context.OrgID, event.EventID)
	requireTiDBSuccess(t, err)
	if len(parts) != 0 {
		t.Fatalf("TiDB reported %d unexpected event parts", len(parts))
	}

	verifyTiDBNotarization(t, pool, reader, event)
	verifyTiDBPIIRedaction(t, pool, reader, event)
}

func verifyTiDBPIIRedaction(t *testing.T, pool *sql.DB, reader *Reader, event coreaudit.Event) {
	t.Helper()
	ctx := t.Context()
	orgID := event.Context.OrgID
	actorID := event.Actor.ID
	ref := uuid.New()
	otherOrg := uuid.New()
	otherRef := uuid.New()
	_, err := pool.ExecContext(
		ctx,
		`
		INSERT INTO audit.pii (pii_ref, org_id, subject_id, payload) VALUES (?, ?, ?, X'0102'), (?, ?, ?, X'0304')
	`,
		ref[:],
		orgID[:],
		actorID[:],
		otherRef[:],
		otherOrg[:],
		actorID[:],
	)
	requireTiDBSuccess(t, err)
	t.Cleanup(func() {
		_, err := pool.ExecContext(
			context.Background(),
			"DELETE FROM audit.pii WHERE pii_ref IN (?, ?)",
			ref[:],
			otherRef[:],
		)
		requireTiDBSuccess(t, err)
	})

	redactor, err := NewTiDBRedactor(ctx, pool)
	requireTiDBSuccess(t, err)
	plan, err := PlanActorRedaction(ctx, reader, redactor, orgID, actorID)
	requireTiDBSuccess(t, err)
	if plan.Unredacted != 1 {
		t.Fatalf("TiDB redaction planned %d payloads, want 1", plan.Unredacted)
	}

	result, err := RedactActorInOrg(ctx, reader, redactor, orgID, actorID)
	requireTiDBSuccess(t, err)
	if result.Redacted != 1 {
		t.Fatalf("TiDB redaction changed %d payloads, want 1", result.Redacted)
	}

	unredacted, err := redactor.CountUnredacted(ctx, []uuid.UUID{ref, otherRef})
	requireTiDBSuccess(t, err)
	if unredacted != 1 {
		t.Fatalf("TiDB redaction left %d payloads across both organizations, want 1", unredacted)
	}

	requireTiDBSuccess(t, VerifyTiDBChains(ctx, pool))
}

func verifyTiDBNotarization(t *testing.T, pool *sql.DB, reader *Reader, event coreaudit.Event) {
	t.Helper()
	ctx := t.Context()
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	publicKey, ok := key.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("fixture signing key is not Ed25519")
	}

	keyID := coreaudit.KeyIdentifier(publicKey)
	orgID := event.Context.OrgID
	shard := coreaudit.ShardOf(event.Actor.ID, event.EventID)
	row, err := reader.GetByID(ctx, event.EventID)
	requireTiDBSuccess(t, err)
	root, manifest := coreaudit.MerkleAndManifest([]coreaudit.ChainHead{
		{Shard: shard, Seq: row.Seq, Hash: row.RowHash},
	})
	signer := &Notarizer{}
	signer.tidb, signer.keyID, signer.host = pool, keyID, "fixture"
	requireTiDBSuccess(
		t,
		signer.writeNotarization(ctx, orgID, root, manifest, ed25519.Sign(key, root)),
	)
	t.Cleanup(func() {
		_, err := pool.ExecContext(
			context.Background(),
			"DELETE FROM audit.notarizations WHERE org_id = ?",
			orgID[:],
		)
		requireTiDBSuccess(t, err)
	})

	signerSet, err := coreaudit.ParseSignerSet(keyID)
	requireTiDBSuccess(t, err)
	report, err := reader.VerifySigners(
		ctx,
		coreaudit.SignerCheck{
			Set:                   signerSet,
			LocalPub:              publicKey,
			Since:                 event.OccurredAt,
			AcknowledgeUnverified: false,
		},
	)
	requireTiDBSuccess(t, err)
	if report.SignatureVerified != 1 || report.SignatureFailed != 0 {
		t.Fatalf(
			"TiDB signer verification accepted %d and rejected %d signatures",
			report.SignatureVerified,
			report.SignatureFailed,
		)
	}
}
