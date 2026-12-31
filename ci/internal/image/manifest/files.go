package manifest

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"goodkind.io/tack/ci/internal/image/reference"
)

func readTags(path string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		slog.Error(
			"manifest.tag_file_read_failed",
			slog.String("path", path),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("read tag file %s: %w", path, err)
	}

	var tags []string

	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			tags = append(tags, trimmed)
		}
	}

	if len(tags) == 0 {
		slog.Error("manifest.tags_empty", slog.String("path", path), slog.Any("error", errNoTags))

		return nil, errNoTags
	}

	return tags, nil
}

func readDigests(dir string) (map[string]string, error) {
	digests := make(map[string]string, len(architectures))

	for _, arch := range architectures {
		digestPath := filepath.Join(filepath.Clean(dir), arch+".digest")
		raw, err := os.ReadFile(digestPath)
		if err != nil {
			slog.Error(
				"manifest.digest_read_failed",
				slog.String("arch", arch),
				slog.Any("error", err),
			)

			return nil, fmt.Errorf("read %s digest file: %w", arch, err)
		}

		digest := strings.TrimSpace(string(raw))
		if !reference.IsDigest(digest) {
			digestErr := fmt.Errorf("%w for %s: %q", errInvalidDigest, arch, digest)
			slog.Error(
				"manifest.digest_invalid",
				slog.String("arch", arch),
				slog.Any("error", digestErr),
			)

			return nil, digestErr
		}

		digests[arch] = digest
	}

	return digests, nil
}
