package ops

import "errors"

var (
	errConflictingManifestFlags = errors.New("pass exactly one of --request and --manifest")
	errUnreviewedManifest       = errors.New(
		"--request only freezes a manifest; review the frozen manifest and " +
			"execute it with --manifest",
	)
	errMissingAuditReaderDSN = errors.New("the dead-letter commands need AUDIT_READER_DSN")
)
