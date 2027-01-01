package audit

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"
)

// SignerWindow selects all signed checkpoints or a range that includes
// Since and excludes Until. Adjacent ranges never overlap.
type SignerWindow struct {
	All   bool      `json:"all"`
	Since time.Time `json:"since,omitzero"`
	Until time.Time `json:"until,omitzero"`
}

// Validate checks the scope of a signer scan.
//
// A time range requires both endpoints. A full scan omits both.
//
//	SignerWindow{All: true}
func (w SignerWindow) Validate() error {
	if w.All {
		if !w.Since.IsZero() || !w.Until.IsZero() {
			return validationError("audit signers: choose either all records or a time range")
		}

		return nil
	}

	if w.Since.IsZero() || w.Until.IsZero() || !w.Since.Before(w.Until) {
		return validationError("audit signers: supply a start time before the end time")
	}

	return nil
}

// SignerCheck configures one notarization verification run.
type SignerCheck struct {
	SignerWindow

	Set      SignerSet
	LocalPub ed25519.PublicKey
	// AcknowledgeUnverified accepts rows under allowed identifiers without
	// local keys, such as a rotation overlap or a second signing guest.
	AcknowledgeUnverified bool
}

func noteUnknownSigner(
	unknown map[string]*UnknownSigner,
	signingKey string,
	signingHost string,
	timestamp time.Time,
) {
	entry, seen := unknown[signingKey]
	if !seen {
		unknown[signingKey] = &UnknownSigner{
			SigningKey:   signingKey,
			SigningHosts: []string{signingHost},
			Rows:         1,
			First:        timestamp,
			Last:         timestamp,
		}

		return
	}

	entry.Rows++
	if timestamp.Before(entry.First) {
		entry.First = timestamp
	}

	if timestamp.After(entry.Last) {
		entry.Last = timestamp
	}

	if !slices.Contains(entry.SigningHosts, signingHost) {
		entry.SigningHosts = append(entry.SigningHosts, signingHost)
	}
}

// summarizeUnknownSigners orders the summaries by first sighting and logs
// each at error level, one line per identifier rather than one per row.
func summarizeUnknownSigners(
	ctx context.Context,
	unknown map[string]*UnknownSigner,
) []UnknownSigner {
	out := make([]UnknownSigner, 0, len(unknown))
	for _, entry := range unknown {
		sort.Strings(entry.SigningHosts)
		out = append(out, *entry)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].First.Before(out[j].First) })

	for _, entry := range out {
		slog.ErrorContext(
			ctx,
			"audit.signers.unknown_signer",
			slog.String("signing_key", entry.SigningKey),
			slog.String("signing_hosts", strings.Join(entry.SigningHosts, ",")),
			slog.Int("rows", entry.Rows),
			slog.Time("first", entry.First),
			slog.Time("last", entry.Last),
			slog.String("err", "notarizations signed outside the valid signer set"),
		)
	}

	return out
}
