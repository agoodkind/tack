package audit_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"goodkind.io/tack/core/audit"
)

func TestSignerVerifierClassifiesNotarizations(t *testing.T) {
	t.Parallel()

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	local := audit.KeyIdentifier(public)
	const remote = "ed25519:0000000000000001"

	set, err := audit.ParseSignerSet(local + "," + remote)
	if err != nil {
		t.Fatal(err)
	}

	var check audit.SignerCheck
	check.Set = set
	check.LocalPub = public

	verifier, err := audit.NewSignerVerifier(t.Context(), check)
	if err != nil {
		t.Fatal(err)
	}

	var entry audit.Notarization
	entry.SigningKey = local
	entry.Root = []byte("root")
	entry.Signature = ed25519.Sign(private, entry.Root)
	verifier.Observe(t.Context(), entry)

	entry.Root = []byte("changed")
	verifier.Observe(t.Context(), entry)

	entry.SigningKey = remote
	verifier.Observe(t.Context(), entry)

	entry.SigningKey = "unknown"
	verifier.Observe(t.Context(), entry)

	report := verifier.Report(t.Context())
	if report.RowsScanned != 4 || report.Accepted != 3 || report.SignatureVerified != 1 ||
		report.SignatureFailed != 1 || report.AllowedUnverifiedHere != 1 ||
		report.RejectedUnknownSigner != 1 || len(report.UnknownSigners) != 1 ||
		report.UnknownSigners[0].SigningKey != entry.SigningKey {
		t.Fatalf("unexpected signer report %+v", report)
	}
}
