package foundationdb

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/google/uuid"
)

func logFingerprint(identifier uuid.UUID) string {
	digest := sha256.Sum256(identifier[:])

	return hex.EncodeToString(digest[:])
}
