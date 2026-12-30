package audit

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"log/slog"
	"strings"
)

// verifiedLocalSigner checks the local key against the signer set.
//
// The check requires a public key and a configured set.
//
// Example:
//
//	SignerCheck{LocalPub: nil}
func verifiedLocalSigner(ctx context.Context, check SignerCheck) (string, error) {
	if !check.Set.Configured() {
		return "", ErrNoSignerSet
	}

	if len(check.LocalPub) != ed25519.PublicKeySize {
		return "", ErrNoLocalKey
	}

	localSigner := KeyIdentifier(check.LocalPub)
	if !check.Set.Allows(localSigner) {
		err := fmt.Errorf(
			"%w: local %s, set %s",
			ErrLocalKeyNotInSet,
			localSigner,
			strings.Join(check.Set.Identifiers(), ","),
		)
		slog.ErrorContext(ctx, "audit.storage.failed", slog.Any("err", err))

		return "", err
	}

	return localSigner, nil
}
