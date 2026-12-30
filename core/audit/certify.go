package audit

import (
	"crypto/ed25519"
	"crypto/sha256"
	"log/slog"

	"github.com/google/uuid"
)

// chainLink retains fixed-width chain coordinates and hashes after each row
// check. The link pass does not retain variable-size context, delta, or
// extra payloads from the full Row (TACK-463).
type chainLink struct {
	Shard    int16
	Seq      int64
	EventID  uuid.UUID
	PrevHash [sha256.Size]byte
	RowHash  [sha256.Size]byte
}

// VerifyBundle checks row hashes, per-shard chain links, the file digest,
// and the manifest signature offline.
//
// The signed manifest selects the rows file. Verification decodes one row at
// a time and retains only fixed-width links.
//
//	manifest.json
func VerifyBundle(dir string, pub ed25519.PublicKey) (*VerifyReport, error) {
	return VerifyBundleWithSigners(dir, pub, SignerSet{ordered: nil, members: nil})
}

// VerifyBundleWithSigners also rejects verification keys outside a
// configured signer set and claimed identifiers that differ from the
// verified key (TACK-437).
//
// A key outside the allowed set fails verification.
//
//	Effect: The verifier rejects the unknown signer.
func VerifyBundleWithSigners(
	dir string,
	pub ed25519.PublicKey,
	signers SignerSet,
) (*VerifyReport, error) {
	report := &VerifyReport{
		BundleDir:           dir,
		RowsScanned:         0,
		HashMatches:         0,
		ChainGapCount:       0,
		ChainBreaks:         nil,
		FileSHA256OK:        false,
		SignatureOK:         false,
		ManifestRowCount:    0,
		ManifestSubject:     "",
		ManifestSigner:      "",
		VerifiedSigner:      "",
		SignerSetConfigured: signers.Configured(),
		SignerAllowed:       false,
	}
	if len(pub) == ed25519.PublicKeySize {
		report.VerifiedSigner = KeyIdentifier(pub)
		report.SignerAllowed = signers.Allows(report.VerifiedSigner)
	}

	manifest, err := readExportManifest(dir)
	if err != nil {
		return nil, err
	}

	report.ManifestSubject = manifest.ExportID.String()
	report.ManifestRowCount = manifest.RowCount
	report.ManifestSigner = manifest.SignatureBy
	report.SignatureOK = manifestSignatureOK(manifest, pub)

	eventsName, err := bundleEventsFileName(manifest)
	if err != nil {
		slog.Error(
			"audit.verify.events_name_rejected",
			slog.String("dir", dir),
			slog.String("err", err.Error()),
		)

		return report, err
	}

	links, err := scanBundleRows(dir, eventsName, report, manifest)
	if err != nil {
		return report, err
	}

	verifyChainLinks(report, links)

	return report, nil
}
