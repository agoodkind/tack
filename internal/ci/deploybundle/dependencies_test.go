package deploybundle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStageAssetChecksDigestBeforeWriting(t *testing.T) {
	const assetPath = "charts/fixture.tgz"
	const contents = "fixture chart archive"
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(contents))
		}),
	)
	t.Cleanup(server.Close)

	directory := t.TempDir()
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatalf("open the bundle directory: %v", err)
	}

	t.Cleanup(func() {
		_ = root.Close()
	})

	dependency := asset{
		Path:   assetPath,
		URL:    server.URL,
		SHA256: fmt.Sprintf("%x", sha256.Sum256(nil)),
	}
	target := filepath.Join(directory, assetPath)
	if err := writeAsset(t.Context(), server.Client(), root, dependency); !errors.Is(
		err,
		errAssetHash,
	) {
		t.Fatalf("stage asset with incorrect digest: %v", err)
	}

	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("inspect destination after digest mismatch: %v", err)
	}

	dependency.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
	if err := writeAsset(t.Context(), server.Client(), root, dependency); err != nil {
		t.Fatalf("stage asset with expected digest: %v", err)
	}

	staged, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read staged asset: %v", err)
	}

	if string(staged) != contents {
		t.Fatalf("staged asset differs from downloaded content")
	}
}
