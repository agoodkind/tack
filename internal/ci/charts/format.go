package charts

import (
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	checksumLineFields = 2
	markerPrefix       = "<!-- tack-release:"
	markerSuffix       = " -->"
)

var (
	sha256HexPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	chartNamePattern  = regexp.MustCompile(`^[a-z0-9-]+$`)
	ociRefPattern     = regexp.MustCompile(`^oci://[^[:space:]@]+@sha256:[0-9a-f]{64}$`)
	errEmptyChecksums = errors.New("checksum file contains no entries")
	errInvalidLine    = errors.New("checksum line must contain a SHA-256 hex digest and local path")
	errInvalidChart   = errors.New(
		"chart reference entry must use chart=oci://...@sha256:... format",
	)
	errEmptyCharts = errors.New("chart reference list must contain at least one entry")
)

// ChecksumEntry maps one local chart asset path to its expected SHA-256 digest.
type ChecksumEntry struct {
	Digest   string
	FileName string
}

// ChartReference maps a published Helm chart name to its digest-pinned OCI URL.
type ChartReference struct {
	Name      string
	Reference string
}

// ParseChecksums parses sha256sum lines and rejects malformed digests or
// non-local paths.
//
// Example:
//
//	entries, err := charts.ParseChecksums(digest + "  operator.yaml\n")
//	if err != nil {
//		return err
//	}
//	fmt.Println(len(entries))
func ParseChecksums(raw string) ([]ChecksumEntry, error) {
	lines := strings.Split(raw, "\n")
	entries := make([]ChecksumEntry, 0, len(lines))

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		fields := strings.Fields(trimmed)
		if len(fields) != checksumLineFields {
			err := fmt.Errorf("%w: %q", errInvalidLine, line)
			slog.Error("charts.checksum_invalid", slog.Any("error", err))

			return nil, err
		}

		digest, fileName := fields[0], fields[1]
		if !sha256HexPattern.MatchString(digest) || !filepath.IsLocal(fileName) {
			err := fmt.Errorf("%w: %q", errInvalidLine, line)
			slog.Error("charts.checksum_invalid", slog.Any("error", err))

			return nil, err
		}

		entries = append(entries, ChecksumEntry{Digest: digest, FileName: fileName})
	}

	if len(entries) == 0 {
		return nil, errEmptyChecksums
	}

	return entries, nil
}

// ParseChartReferences parses newline-separated OCI chart references in
// chart=oci://...@sha256:... format.
//
// Example:
//
//	refs, err := charts.ParseChartReferences("tack=oci://ghcr.io/agoodkind/tack@sha256:" + digest)
//	if err != nil {
//		return err
//	}
//	fmt.Println(refs[0].Name)
func ParseChartReferences(raw string) ([]ChartReference, error) {
	lines := strings.Split(raw, "\n")
	refs := make([]ChartReference, 0, len(lines))

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		chartName, ref, hasEquals := strings.Cut(trimmed, "=")
		if !hasEquals || !chartNamePattern.MatchString(chartName) ||
			!ociRefPattern.MatchString(ref) {
			err := fmt.Errorf("%w: %q", errInvalidChart, trimmed)
			slog.Error("charts.reference_invalid", slog.Any("error", err))

			return nil, err
		}

		refs = append(refs, ChartReference{Name: chartName, Reference: ref})
	}

	if len(refs) == 0 {
		return nil, errEmptyCharts
	}

	return refs, nil
}

// FormatReleaseNotes appends container image and OCI Helm chart tables plus an
// idempotency marker to existingBody, returning changed=false when the marker
// already exists.
//
// Example:
//
//	updated, changed := charts.FormatReleaseNotes(body, sha, serverRef, auditRef, openSearchRef, refs)
//	if changed {
//		fmt.Println(updated)
//	}
func FormatReleaseNotes(
	existingBody string,
	commitSHA string,
	serverRef string,
	auditRef string,
	openSearchRef string,
	charts []ChartReference,
) (string, bool) {
	markerParts := make([]string, 0, len(charts))
	for _, entry := range charts {
		markerParts = append(markerParts, entry.Name+"="+entry.Reference)
	}

	marker := fmt.Sprintf(
		"%s%s:%s:%s:%s:%s%s",
		markerPrefix,
		commitSHA,
		serverRef,
		auditRef,
		openSearchRef,
		strings.Join(markerParts, ","),
		markerSuffix,
	)

	if strings.Contains(existingBody, marker) {
		return existingBody, false
	}

	var builder strings.Builder
	builder.WriteString(existingBody)
	builder.WriteString("\n\n## Container images\n\n")
	builder.WriteString("| Image | Reference |\n")
	builder.WriteString("| --- | --- |\n")
	builder.WriteString("| tack-server | ")
	builder.WriteString(serverRef)
	builder.WriteString(" |\n")
	builder.WriteString("| tack-audit-consumer | ")
	builder.WriteString(auditRef)
	builder.WriteString(" |\n")
	builder.WriteString("| tack-opensearch | ")
	builder.WriteString(openSearchRef)
	builder.WriteString(" |\n\n")
	builder.WriteString("## Helm charts\n\n")
	builder.WriteString("| Chart | Reference |\n")
	builder.WriteString("| --- | --- |\n")

	for _, entry := range charts {
		builder.WriteString("| ")
		builder.WriteString(entry.Name)
		builder.WriteString(" | ")
		builder.WriteString(entry.Reference)
		builder.WriteString(" |\n")
	}

	builder.WriteByte('\n')
	builder.WriteString(marker)
	builder.WriteByte('\n')

	return builder.String(), true
}
