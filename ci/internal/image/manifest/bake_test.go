package manifest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBakeDigests(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.build.yaml")
	if err := os.WriteFile(
		compose,
		[]byte("services:\n  tack-ops: {}\n  tack-server: {}\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	write := func(arch, ops, server string) {
		t.Helper()
		raw := fmt.Sprintf(
			`{"tack-ops":{"containerimage.digest":%q},"tack-server":{"containerimage.digest":%q}}`,
			ops,
			server,
		)
		if err := os.WriteFile(filepath.Join(dir, arch+".json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	first := "sha256:" + strings.Repeat("a", 64)
	second := "sha256:" + strings.Repeat("b", 64)
	write("amd64", first, second)
	write("arm64", second, first)
	images, err := bakeDigests(compose, dir)
	if err != nil {
		t.Fatal(err)
	}

	if images["tack-ops"]["amd64"] != first || images["tack-ops"]["arm64"] != second ||
		images["tack-server"]["amd64"] != second || images["tack-server"]["arm64"] != first {
		t.Fatalf("unexpected platform digests: %v", images)
	}

	write("arm64", "", first)
	if _, err := bakeDigests(compose, dir); !errors.Is(err, errInvalidDigest) ||
		!strings.Contains(err.Error(), "tack-ops on arm64") {
		t.Fatalf("expected a missing arm64 digest for tack-ops, got %v", err)
	}
}
