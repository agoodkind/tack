package audit

import (
	"crypto/ed25519"
	"testing"
)

func TestParseSignerSetAcceptsTrimsAndDedupes(t *testing.T) {
	t.Parallel()
	set, err := ParseSignerSet(
		" ed25519:12bdb0b77570f79e, ed25519:f04a5d764fecb815 ,ed25519:12bdb0b77570f79e,, ",
	)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if !set.Configured() {
		t.Fatal("a set with two members reports unconfigured")
	}

	if got := set.Identifiers(); len(got) != 2 || got[0] != "ed25519:12bdb0b77570f79e" ||
		got[1] != "ed25519:f04a5d764fecb815" {
		t.Fatalf("identifiers = %v, want the two listed once each in order", got)
	}

	if !set.Allows("ed25519:f04a5d764fecb815") || set.Allows("ed25519:0000000000000000") {
		t.Fatal("membership is wrong")
	}
}

func TestParseSignerSetRefusesAMalformedEntry(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"ed25519:12bdb0b77570f79",
		"12bdb0b77570f79e",
		"ed25519:12BDB0B77570F79E",
		"rsa:12bdb0b77570f79e",
	} {
		if _, err := ParseSignerSet(raw); err == nil {
			t.Fatalf("parse %q accepted, want a shape error", raw)
		}
	}

	empty, err := ParseSignerSet("")
	if err != nil || empty.Configured() {
		t.Fatalf(
			"empty = (%v, configured %v), want an unconfigured set without an error",
			err,
			empty.Configured(),
		)
	}
}

// TestLoadedKeyIdentifierMatchesPublicKey checks the loaded key's identifier
// against the public-key derivation and accepted identifier format.
func TestLoadedKeyIdentifierMatchesPublicKey(t *testing.T) {
	t.Parallel()
	keyPath := writeTempSigningKey(t)
	priv, id, err := LoadEd25519Key(keyPath)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("public half is not ed25519")
	}

	if id != KeyIdentifier(pub) {
		t.Fatalf("loaded id %s != KeyIdentifier %s", id, KeyIdentifier(pub))
	}

	if !keyIdentifierShape.MatchString(id) {
		t.Fatalf("identifier %q is not the shape the set accepts", id)
	}
}
