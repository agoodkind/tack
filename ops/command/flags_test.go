package command

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
)

// TestAuditSignersCommandAppliesVerificationFlags runs the command against
// a migrated ledger with a local signer and another signer. It checks that
// --allow-unverified and --since change verification results and exit status.
// The config supplies the signer set, local key, and reader DSN.
func TestAuditSignersCommandAppliesVerificationFlags(t *testing.T) {
	dsn := tidbtest.Engine.TiDB(t)
	ctx := context.Background()
	pool := tidbtest.Engine.TiDBPool(t, dsn)
	orgID := uuid.Must(uuid.NewV7())
	t.Cleanup(func() {
		_, _ = pool.ExecContext(ctx, `DELETE FROM audit.notarizations WHERE org_id = ?`, orgID[:])
	})

	dir := t.TempDir()
	keyPath := writeVerifyTestKey(t, dir)
	localPriv, localID, err := loadAuditKey(keyPath)
	if err != nil {
		t.Fatalf("load key: %v", err)
	}

	otherPub, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("other key: %v", err)
	}

	otherID := audit.KeyIdentifier(otherPub)
	since := time.Now().UTC().Add(-time.Minute)
	insertSignedNotarization(t, pool, orgID, localPriv, localID, since.Add(time.Second))
	insertSignedNotarization(t, pool, orgID, otherPriv, otherID, since.Add(2*time.Second))

	run := func(signers string, allowUnverified bool, sinceFlag string) error {
		factory := &cli.Factory{
			Cfg: &config.Config{
				AuditReaderDSN:      dsn,
				AuditSigningKeyPath: keyPath,
				AuditValidSigners:   signers,
			},
			In:  nil,
			Out: os.Stdout,
			Err: os.Stderr,
		}
		input := auditSignersInput{
			InputMarker:     clispec.InputMarker{},
			Since:           sinceFlag,
			Until:           since.Add(time.Hour).Format(time.RFC3339),
			Signers:         "",
			Pub:             "",
			AllowUnverified: allowUnverified,
			All:             false,
		}

		return auditSignersOp(factory).Run(ctx, input, clispec.NewCLISink(factory))
	}

	sinceFlag := since.Format(time.RFC3339)
	if err := run(localID, false, sinceFlag); err == nil ||
		!strings.Contains(err.Error(), otherID) {
		t.Fatalf("err = %v, want the other key rejected by name", err)
	}

	if err := run(localID+","+otherID, false, sinceFlag); err == nil ||
		!strings.Contains(err.Error(), "allow-unverified") {
		t.Fatalf("err = %v, want the other key's row to fail as unverified without the flag", err)
	}

	if err := run(localID+","+otherID, true, sinceFlag); err != nil {
		t.Fatalf("err = %v, want the acknowledged run to pass", err)
	}

	// A --since after both rows excludes them from this org's query results.
	// The command must not reject the other key's excluded row.
	if err := run(localID, false, since.Add(time.Minute).Format(time.RFC3339)); err != nil {
		t.Fatalf("err = %v, want --since to exclude the older rows", err)
	}
}

func insertSignedNotarization(
	t *testing.T,
	pool *sql.DB,
	orgID uuid.UUID,
	priv ed25519.PrivateKey,
	signingKey string,
	at time.Time,
) {
	t.Helper()
	root := make([]byte, 32)
	if _, err := rand.Read(root); err != nil {
		t.Fatalf("root: %v", err)
	}

	_, err := pool.ExecContext(
		context.Background(),
		`
		INSERT INTO audit.notarizations (org_id, notarized_at, merkle_root, shard_heads, signature, signing_key, signing_host)
		VALUES (?, ?, ?, ?, ?, ?, 'command-test')
	`,
		orgID[:],
		at.UTC().Truncate(time.Microsecond),
		root,
		[]byte("[]"),
		ed25519.Sign(priv, root),
		signingKey,
	)
	if err != nil {
		t.Fatalf("insert notarization: %v", err)
	}
}
