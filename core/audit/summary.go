package audit

import (
	"fmt"
	"strings"
)

// VerifyReport summarizes export bundle integrity checks.
type VerifyReport struct {
	BundleDir     string
	RowsScanned   int
	HashMatches   int
	ChainGapCount int
	ChainBreaks   []string
	FileSHA256OK  bool
	SignatureOK   bool
	// ManifestRowCount records the claimed count for comparison with
	// RowsScanned.
	ManifestRowCount int
	ManifestSubject  string
	// ManifestSigner records the claimed signer; VerifiedSigner records the
	// verification key's identifier. A configured set checks the verified key
	// and requires both identifiers to match. Without a set, the report records
	// these identifiers without judging membership or matching their spelling.
	ManifestSigner      string
	VerifiedSigner      string
	SignerSetConfigured bool
	SignerAllowed       bool
}

// Err returns all failed integrity checks or nil for a verified bundle.
//
// A verified bundle yields a nil error.
//
//	nil
func (r *VerifyReport) Err() error {
	var failures []string
	if !r.FileSHA256OK {
		failures = append(failures, "the events file digest does not match the manifest")
	}

	if !r.SignatureOK {
		failures = append(failures, "the manifest signature did not verify")
	}

	// A valid signature does not authorize a key outside the configured set
	// (TACK-437).
	if r.SignerSetConfigured && !r.SignerAllowed {
		failures = append(
			failures,
			fmt.Sprintf(
				"the key the signature verified under, %s, is outside the valid signer set",
				r.VerifiedSigner,
			),
		)
	}

	// Require the claimed identifier to match the verification key when a set
	// is configured. Older bundles use different identifiers without a set.
	if r.SignerSetConfigured && r.ManifestSigner != r.VerifiedSigner {
		failures = append(
			failures,
			fmt.Sprintf(
				"the manifest names signer %s but its signature verified under %s",
				r.ManifestSigner,
				r.VerifiedSigner,
			),
		)
	}

	if len(r.ChainBreaks) > 0 {
		failures = append(
			failures,
			fmt.Sprintf("%d chain break(s), first: %s", len(r.ChainBreaks), r.ChainBreaks[0]),
		)
	}

	// Filtered exports can omit sequence numbers legitimately. Report gaps
	// without rejecting them; reject hash mismatches and broken links instead.
	if r.HashMatches != r.RowsScanned {
		failures = append(
			failures,
			fmt.Sprintf(
				"%d of %d rows failed their hash check",
				r.RowsScanned-r.HashMatches,
				r.RowsScanned,
			),
		)
	}

	// Check the actual row count even when the signature and digest verify.
	if r.ManifestRowCount != r.RowsScanned {
		failures = append(
			failures,
			fmt.Sprintf(
				"the manifest declares %d rows but the events file contains %d",
				r.ManifestRowCount,
				r.RowsScanned,
			),
		)
	}

	if len(failures) == 0 {
		return nil
	}

	return validationError(
		fmt.Sprintf("bundle %s failed verification: %s", r.BundleDir, strings.Join(failures, "; ")),
	)
}
