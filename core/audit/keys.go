package audit

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"os"
)

// LoadEd25519Key reads a signing key and returns its public key identifier.
//
// The file must contain a PEM block with an Ed25519 private key in PKCS#8
// format.
//
// Example error for an empty file:
//
//	"audit signing key: not PEM"
func LoadEd25519Key(path string) (ed25519.PrivateKey, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		slog.Error("audit.signing_key.load_failed", slog.String("err", err.Error()))

		return nil, "", fmt.Errorf("read signing key: %w", err)
	}

	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, "", errAuditSigningKeyNotPEM
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		slog.Error("audit.signing_key.load_failed", slog.String("err", err.Error()))

		return nil, "", fmt.Errorf("audit signing key: %w", err)
	}

	privateKey, valid := parsed.(ed25519.PrivateKey)
	if !valid {
		return nil, "", errAuditSigningKeyNotEd25519
	}

	pub, valid := privateKey.Public().(ed25519.PublicKey)
	if !valid {
		return nil, "", errAuditSigningKeyPublicHalfIsNotEd25519
	}

	return privateKey, KeyIdentifier(pub), nil
}

// GenerateAuditSigningKey writes a fresh Ed25519 private key in PKCS#8 PEM
// format to path for the operator workflow.
//
// The file begins with the private key header.
//
//	-----BEGIN PRIVATE KEY-----
func GenerateAuditSigningKey(path string) error {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		slog.Error("audit.signing_key.generate_failed", slog.String("err", err.Error()))

		return fmt.Errorf("generate audit signing key: %w", err)
	}

	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		slog.Error("audit.signing_key.encode_failed", slog.String("err", err.Error()))

		return fmt.Errorf("encode audit signing key: %w", err)
	}

	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})

	if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
		slog.Error("audit.signing_key.write_failed", slog.String("err", err.Error()))

		return fmt.Errorf("write audit signing key %s: %w", path, err)
	}

	return nil
}
