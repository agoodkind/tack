package audit

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"log/slog"

	"github.com/google/uuid"
)

// ShardCount sets the number of parallel (org, shard) hash chains for new
// ledger writes. Each audit.events row stores its shard. Verification reads
// existing chain heads, including closed chains from an earlier shard count.
// The int16 column and two-byte Kafka key can represent this count. Kafka's
// partition count remains independent; the consumer derives the shard from
// the payload. ShardOf requires a power of two for its checksum mask. Count
// changes apply only to future writes. Follow the forward-only procedure in
// docs/runbooks/audit/shards.md (TACK-306).
const ShardCount = 256

// shardMask turns a checksum into a shard in [0, ShardCount).
const shardMask = ShardCount - 1

// The mask is only a modulus when ShardCount is a power of two; any other
// value fails to compile here (index out of range on a one-element array).
var _ = [1]struct{}{}[ShardCount&shardMask]

// ShardOf selects the hash chain for an event within its organization.
//
// The checksum includes both identifiers so one actor can write to several
// chains.
//
// Example:
//
//	0
func ShardOf(actor, eventID uuid.UUID) int16 {
	var buf [32]byte
	copy(buf[0:16], actor[:])
	copy(buf[16:32], eventID[:])

	return int16(crc32.ChecksumIEEE(buf[:]) & shardMask)
}

// hashRow returns sha256(prevHash || canonical(payload)). prevHash is the
// chain head before this row; an empty slice is used for the very first row
// per (org, shard).
func hashRow[T rowHashPayloadV1 | rowHashPayloadV2 | rowHashPayloadV3](
	prevHash []byte,
	payload T,
) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		slog.Error("audit.hash.encode_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("marshal audit hash payload: %w", err)
	}

	return hashEncodedRow(prevHash, raw)
}

func hashEncodedRow(prevHash, raw []byte) ([]byte, error) {
	canonical, err := canonicalJSON(raw)
	if err != nil {
		return nil, err
	}

	digest := sha256.New()
	digest.Write(prevHash)
	// Length prefix prevents collision between (prev || X) and (prev || Y)
	// where X and Y differ only in where the boundary is read.
	var lp [8]byte
	binary.BigEndian.PutUint64(lp[:], uint64(len(canonical)))
	digest.Write(lp[:])
	digest.Write(canonical)

	return digest.Sum(nil), nil
}
