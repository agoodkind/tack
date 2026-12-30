package overlay

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

var errUnexpectedPatchFiles = errors.New("overlay patch must modify exactly one file")

// applyUnifiedPatch parses and applies a unified diff to upstream using
// go-gitdiff and returns the patched bytes.
func applyUnifiedPatch(upstream, patch string) ([]byte, error) {
	files, _, err := gitdiff.Parse(strings.NewReader(patch))
	if err != nil {
		slog.Error("overlay.patch_parse_failed", slog.Any("error", err))

		return nil, fmt.Errorf("parse unified diff: %w", err)
	}

	if len(files) != 1 {
		countErr := fmt.Errorf("%w: got %d", errUnexpectedPatchFiles, len(files))
		slog.Error(
			"overlay.patch_file_count_invalid",
			slog.Int("files", len(files)),
			slog.Any("error", countErr),
		)

		return nil, countErr
	}

	var output bytes.Buffer
	if err := gitdiff.Apply(&output, strings.NewReader(upstream), files[0]); err != nil {
		slog.Error("overlay.patch_apply_failed", slog.Any("error", err))

		return nil, fmt.Errorf("apply unified diff: %w", err)
	}

	return output.Bytes(), nil
}
