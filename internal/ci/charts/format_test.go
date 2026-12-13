package charts_test

import (
	"strings"
	"testing"

	"goodkind.io/tack/internal/ci/charts"
)

const (
	testDigestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testDigestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testSHA     = "0123456789abcdef0123456789abcdef01234567"
)

func TestParseChecksums(t *testing.T) {
	t.Parallel()

	raw := testDigestA + "  operator.yaml\n" + testDigestB + "  crds/clusters.yaml\n"
	entries, err := charts.ParseChecksums(raw)
	if err != nil {
		t.Fatalf("ParseChecksums returned unexpected error: %v", err)
	}

	if len(entries) != 2 || entries[0].FileName != "operator.yaml" ||
		entries[1].Digest != testDigestB {
		t.Fatalf("unexpected checksum entries: %+v", entries)
	}

	if _, err := charts.ParseChecksums(testDigestA + "  ../escape.yaml\n"); err == nil {
		t.Fatal("expected ParseChecksums to reject path traversal")
	}
}

func TestParseChartReferences(t *testing.T) {
	t.Parallel()

	input := "tack=oci://ghcr.io/agoodkind/tack@sha256:" + testDigestA + "\n" +
		"tack-tidb=oci://ghcr.io/agoodkind/tack-tidb@sha256:" + testDigestB + "\n"

	refs, err := charts.ParseChartReferences(input)
	if err != nil {
		t.Fatalf("ParseChartReferences returned unexpected error: %v", err)
	}

	if len(refs) != 2 || refs[0].Name != "tack" || refs[1].Name != "tack-tidb" {
		t.Fatalf("unexpected chart references: %+v", refs)
	}

	if _, err := charts.ParseChartReferences("tack=https://example.test/chart.tgz\n"); err == nil {
		t.Fatal("expected ParseChartReferences to reject non-OCI references")
	}
}

func TestFormatReleaseNotesIdempotent(t *testing.T) {
	t.Parallel()

	refs := []charts.ChartReference{
		{Name: "tack", Reference: "oci://ghcr.io/agoodkind/tack@sha256:" + testDigestA},
	}
	serverRef := "ghcr.io/agoodkind/tack-server@sha256:" + testDigestA
	auditRef := "ghcr.io/agoodkind/tack-audit-consumer@sha256:" + testDigestB

	first, changed := charts.FormatReleaseNotes("## Existing", testSHA, serverRef, auditRef, refs)
	if !changed {
		t.Fatal("expected initial annotation to report changed=true")
	}

	if !strings.Contains(first, "| tack | oci://ghcr.io/agoodkind/tack@sha256:"+testDigestA+" |") {
		t.Fatalf("missing chart row in release notes:\n%s", first)
	}

	second, changed := charts.FormatReleaseNotes(first, testSHA, serverRef, auditRef, refs)
	if changed || second != first {
		t.Fatal("expected repeated annotation to be a no-op")
	}
}
