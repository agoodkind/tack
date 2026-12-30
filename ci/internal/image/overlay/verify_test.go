package overlay_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"goodkind.io/tack/ci/internal/image/overlay"
)

func TestVerifyBytesMatchesAndDetectsDrift(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	upstream := "line1\nline2\nline3\n"
	patched := "line1\nline2-edited\nline3\n"
	patchText := "--- upstream\n+++ overlay\n@@ -1,3 +1,3 @@\n line1\n-line2\n+line2-edited\n line3\n"

	sum := sha256.Sum256([]byte(upstream))
	shaFile := filepath.Join(dir, "upstream.sha256")
	patchFile := filepath.Join(dir, "file.patch")
	overlayFile := filepath.Join(dir, "overlay")

	if err := os.WriteFile(shaFile, []byte(hex.EncodeToString(sum[:])+"\n"), 0o600); err != nil {
		t.Fatalf("write sha: %v", err)
	}

	if err := os.WriteFile(patchFile, []byte(patchText), 0o600); err != nil {
		t.Fatalf("write patch: %v", err)
	}

	if err := os.WriteFile(overlayFile, []byte(patched), 0o600); err != nil {
		t.Fatalf("write overlay: %v", err)
	}

	if err := overlay.VerifyBytes([]byte(upstream), overlayFile, shaFile, patchFile); err != nil {
		t.Fatalf("VerifyBytes valid fixture failed: %v", err)
	}

	if err := overlay.VerifyBytes(
		[]byte("changed\n"),
		overlayFile,
		shaFile,
		patchFile,
	); err == nil {
		t.Fatal("VerifyBytes accepted mismatched upstream sha256")
	}

	if err := os.WriteFile(overlayFile, []byte("drifted\n"), 0o600); err != nil {
		t.Fatalf("write drifted overlay: %v", err)
	}

	if err := overlay.VerifyBytes([]byte(upstream), overlayFile, shaFile, patchFile); err == nil {
		t.Fatal("VerifyBytes accepted drifted overlay content")
	}
}
