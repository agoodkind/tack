package audit

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestVerifyBundleRejectsASignerOutsideTheSet checks valid signatures against
// accepting and rejecting sets, then rejects a false signer claim independently.
func TestVerifyBundleRejectsASignerOutsideTheSet(t *testing.T) {
	t.Parallel()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	orgID := uuid.Must(uuid.NewV7())
	dir := t.TempDir()
	now := time.Now().UTC()
	filter := QueryFilter{
		OrgID:  orgID,
		Oldest: now.Add(-2 * time.Hour),
		Latest: now.Add(time.Hour),
		Limit:  0,
	}
	if _, err := Export(
		context.Background(),
		exportTestRows(t, orgID, 3, nil),
		priv,
		KeyIdentifier(pub),
		filter,
		dir,
	); err != nil {
		t.Fatalf("export: %v", err)
	}

	allowed, err := ParseSignerSet(KeyIdentifier(pub))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	report, err := VerifyBundleWithSigners(dir, pub, allowed)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if !report.SignerSetConfigured || !report.SignerAllowed ||
		report.ManifestSigner != KeyIdentifier(pub) {
		t.Fatalf(
			"report = configured %v allowed %v signer %s, want the signer accepted",
			report.SignerSetConfigured,
			report.SignerAllowed,
			report.ManifestSigner,
		)
	}

	if err := report.Err(); err != nil {
		t.Fatalf("a bundle signed inside the set failed: %v", err)
	}

	other, err := ParseSignerSet("ed25519:0000000000000000")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	report, err = VerifyBundleWithSigners(dir, pub, other)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if !report.SignatureOK {
		t.Fatal("the signature stopped verifying; the test is not isolating the set check")
	}

	verdict := report.Err()
	if verdict == nil || !strings.Contains(verdict.Error(), "outside the valid signer set") ||
		!strings.Contains(verdict.Error(), KeyIdentifier(pub)) {
		t.Fatalf("verdict = %v, want a rejection naming the verifying key", verdict)
	}

	unconfigured, err := VerifyBundleWithSigners(dir, pub, SignerSet{ordered: nil, members: nil})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if unconfigured.SignerSetConfigured || unconfigured.Err() != nil {
		t.Fatalf(
			"an unconfigured set must not reject the bundle: configured %v err %v",
			unconfigured.SignerSetConfigured,
			unconfigured.Err(),
		)
	}

	// Authorize the verification key, not the manifest's claimed identifier.
	// A false claim still fails even when the verified key belongs to the set.
	claimDir := t.TempDir()
	if _, err := Export(
		context.Background(),
		exportTestRows(t, orgID, 2, nil),
		priv,
		"ed25519:0000000000000000",
		filter,
		claimDir,
	); err != nil {
		t.Fatalf("export with a false signer claim: %v", err)
	}

	claimed, err := VerifyBundleWithSigners(claimDir, pub, allowed)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}

	if !claimed.SignatureOK || !claimed.SignerAllowed ||
		claimed.VerifiedSigner != KeyIdentifier(pub) {
		t.Fatalf("report = %+v, want the verifying key allowed and the signature valid", *claimed)
	}

	if verdict := claimed.Err(); verdict == nil ||
		!strings.Contains(verdict.Error(), "names signer ed25519:0000000000000000") {
		t.Fatalf("verdict = %v, want the manifest's false signer claim rejected", verdict)
	}
}

func writeTempSigningKey(t *testing.T) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})
	path := filepath.Join(t.TempDir(), "audit-test.pem")
	if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	return path
}
