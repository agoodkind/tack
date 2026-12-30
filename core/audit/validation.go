package audit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
)

// ManifestValidator checks consecutive parts against a read declaration.
type ManifestValidator struct {
	root       hash.Hash
	parts      uint32
	identities uint64
}

// NewManifestValidator starts a manifest check.
//
// Use a separate validator for each event.
//
// Example first part index:
//
//	0
func NewManifestValidator() *ManifestValidator {
	return &ManifestValidator{root: sha256.New(), parts: 0, identities: 0}
}

// Add checks a part and returns the first violation or an empty string.
//
// The validator counts targets and updates the digest in index order.
//
// Example result when the second part has index 2:
//
//	"does not provide read manifest part 1 in index order"
func (v *ManifestValidator) Add(part ManifestPart, validateIdentities bool) string {
	if part.Index != v.parts {
		return fmt.Sprintf("does not provide read manifest part %d in index order", v.parts)
	}

	if len(part.Payload) > EventPartMaxBytes || sha256Hex(part.Payload) != part.Digest {
		return fmt.Sprintf(
			"has read manifest part %d with a payload that exceeds the size limit or does not match its digest",
			part.Index,
		)
	}

	count := manifestPayloadCount(part.Payload, validateIdentities)
	if count == 0 {
		return fmt.Sprintf(
			"has read manifest part %d that does not decode as a valid list of read targets",
			part.Index,
		)
	}

	_, _ = v.root.Write(part.Payload)
	v.parts++
	v.identities += count

	return ""
}

// Finish compares the accumulated evidence with the declaration.
//
// It checks the part count and digest before the optional identity count.
//
// Example result for an incomplete manifest:
//
//	"has 2 of 3 read manifest parts"
func (v *ManifestValidator) Finish(read *ReadEvidence, checkCount bool) string {
	if v.parts != read.ManifestParts {
		return fmt.Sprintf("has %d of %d read manifest parts", v.parts, read.ManifestParts)
	}

	if hex.EncodeToString(v.root.Sum(nil)) != read.ManifestSHA256 {
		return "has read manifest parts that do not match the manifest digest"
	}

	if checkCount && v.identities != read.Count {
		return fmt.Sprintf("has %d of %d declared read identities", v.identities, read.Count)
	}

	return ""
}

// manifestPayloadCount counts a valid, nonempty list of read targets.
func manifestPayloadCount(payload []byte, validateIdentities bool) uint64 {
	var targets []Target
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&targets) != nil || len(targets) == 0 ||
		len(targets) > ReadManifestMaxEntries {
		return 0
	}

	if !decoderAtEnd(decoder) {
		return 0
	}

	var count uint64

	for _, target := range targets {
		if validateIdentities && validateTarget(target) != nil {
			return 0
		}

		count++
	}

	return count
}

// Verification reports the counts and digest after validation.
//
// Call Finish first to compare the parts with the declaration.
//
// Example:
//
//	ManifestVerification{IdentityCount: 7, PartCount: 2}
func (v *ManifestValidator) Verification(read *ReadEvidence) ManifestVerification {
	return ManifestVerification{
		DeclaredCount:    read.Count,
		IdentityCount:    v.identities,
		DeclaredParts:    read.ManifestParts,
		PartCount:        v.parts,
		DeclaredDigest:   read.ManifestSHA256,
		RecomputedDigest: hex.EncodeToString(v.root.Sum(nil)),
		PayloadVerified:  true,
	}
}

// ManifestPartDigest contains a part index and its SHA-256 digest.
type ManifestPartDigest struct {
	Index  uint32
	Digest string
}

// ManifestVerification contains safe metadata from a verified read manifest.
type ManifestVerification struct {
	DeclaredCount    uint64 `json:"declared_count"`
	IdentityCount    uint64 `json:"identity_count"`
	DeclaredParts    uint32 `json:"declared_parts"`
	PartCount        uint32 `json:"part_count"`
	DeclaredDigest   string `json:"declared_digest"`
	RecomputedDigest string `json:"recomputed_digest"`
	PayloadVerified  bool   `json:"payload_verified"`
}
