package audit

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"strings"
)

func verifiedLocalSigner(ctx context.Context, check SignerCheck) (string, error) {
	if !check.Set.Configured() {
		return "", ErrNoSignerSet
	}

	if len(check.LocalPub) != ed25519.PublicKeySize {
		return "", ErrNoLocalKey
	}

	localSigner := KeyIdentifier(check.LocalPub)
	if !check.Set.Allows(localSigner) {
		return "", logAuditStorageFailure(
			ctx,
			fmt.Errorf(
				"%w: local %s, set %s",
				ErrLocalKeyNotInSet,
				localSigner,
				strings.Join(check.Set.Identifiers(), ","),
			),
		)
	}

	return localSigner, nil
}
