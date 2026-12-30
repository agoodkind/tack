package audit

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
)

// ChainHead identifies the last ledger row of a shard.
type ChainHead struct {
	Shard int16
	Seq   int64
	Hash  []byte
}

// MerkleAndManifest computes the Merkle root and JSON manifest.
//
// The function sorts the chain heads by shard before hashing each entry.
//
// Example:
//
//	[]ChainHead{{Shard: 1, Seq: 9}}
func MerkleAndManifest(list []ChainHead) ([]byte, []byte) {
	sort.Slice(list, func(i, j int) bool { return list[i].Shard < list[j].Shard })

	leaves := make([][]byte, 0, len(list))

	manifest := []byte{'['}

	for index, head := range list {
		hasher := sha256.New()
		hasher.Write([]byte{0x00})
		// The hash accepts every write and both integers have fixed widths.
		_ = binary.Write(hasher, binary.BigEndian, head.Shard)
		_ = binary.Write(hasher, binary.BigEndian, head.Seq)
		hasher.Write(head.Hash)
		leaves = append(leaves, hasher.Sum(nil))
		if index > 0 {
			manifest = append(manifest, ',')
		}

		manifest = fmt.Appendf(
			manifest,
			`{"last_hash":"%x","last_seq":%d,"shard":%d}`,
			head.Hash,
			head.Seq,
			head.Shard,
		)
	}

	return merkleRoot(leaves), append(manifest, ']')
}

func merkleRoot(leaves [][]byte) []byte {
	if len(leaves) == 0 {
		empty := sha256.Sum256(nil)

		return empty[:]
	}

	const pairSize = 2

	level := leaves
	for len(level) > 1 {
		next := make([][]byte, 0, (len(level)+1)/pairSize)
		for index := 0; index < len(level); index += pairSize {
			hasher := sha256.New()
			hasher.Write([]byte{0x01})
			hasher.Write(level[index])
			if index+1 < len(level) {
				hasher.Write(level[index+1])
			} else {
				hasher.Write(level[index])
			}

			next = append(next, hasher.Sum(nil))
		}

		level = next
	}

	return level[0]
}
