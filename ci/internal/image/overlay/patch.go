package overlay

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

var (
	errInvalidPatchHunk = errors.New("invalid unified diff hunk header")
	errPatchContext     = errors.New("patch context or removal line does not match upstream")
)

// applyUnifiedPatch applies a unified diff to upstream and returns the
// patched file contents.
func applyUnifiedPatch(upstream, patch string) ([]byte, error) {
	srcLines, trailingNewline := splitLines(upstream)
	patchLines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")

	var out []string
	srcPos := 0
	idx := 0

	for idx < len(patchLines) {
		line := patchLines[idx]
		if !strings.HasPrefix(line, "@@ ") {
			idx++

			continue
		}

		oldStart, oldCount, newCount, err := parseHunkHeader(line)
		if err != nil {
			return nil, err
		}

		targetPos := oldStart - 1
		if oldCount == 0 {
			targetPos = oldStart
		}

		if targetPos < srcPos || targetPos > len(srcLines) {
			rangeErr := fmt.Errorf("%w: hunk start %d out of range", errPatchContext, oldStart)
			slog.Error("overlay.patch_hunk_range_invalid", slog.Any("error", rangeErr))

			return nil, rangeErr
		}

		out = append(out, srcLines[srcPos:targetPos]...)
		srcPos = targetPos
		idx++

		var hunkErr error
		out, srcPos, idx, hunkErr = applyHunk(
			out,
			srcLines,
			patchLines,
			srcPos,
			idx,
			oldCount,
			newCount,
		)
		if hunkErr != nil {
			return nil, hunkErr
		}
	}

	out = append(out, srcLines[srcPos:]...)
	joined := strings.Join(out, "\n")
	if trailingNewline {
		joined += "\n"
	}

	return []byte(joined), nil
}

func applyHunk(
	out []string,
	srcLines []string,
	patchLines []string,
	srcPos int,
	idx int,
	oldCount int,
	newCount int,
) ([]string, int, int, error) {
	seenOld, seenNew := 0, 0

	for idx < len(patchLines) && (seenOld < oldCount || seenNew < newCount) {
		body := patchLines[idx]
		if body == `\ No newline at end of file` {
			idx++

			continue
		}

		if body == "" {
			body = " "
		}

		prefix := body[0]
		text := body[1:]
		switch prefix {
		case ' ':
			if srcPos >= len(srcLines) || srcLines[srcPos] != text {
				ctxErr := fmt.Errorf("%w at line %d", errPatchContext, srcPos+1)
				slog.Error("overlay.patch_context_mismatch", slog.Any("error", ctxErr))

				return nil, 0, 0, ctxErr
			}

			out = append(out, text)
			srcPos++
			seenOld++
			seenNew++
		case '-':
			if srcPos >= len(srcLines) || srcLines[srcPos] != text {
				delErr := fmt.Errorf("%w at line %d", errPatchContext, srcPos+1)
				slog.Error("overlay.patch_delete_mismatch", slog.Any("error", delErr))

				return nil, 0, 0, delErr
			}

			srcPos++
			seenOld++
		case '+':
			out = append(out, text)
			seenNew++
		default:
			prefixErr := fmt.Errorf("%w: unexpected line prefix %q", errInvalidPatchHunk, prefix)
			slog.Error("overlay.patch_prefix_invalid", slog.Any("error", prefixErr))

			return nil, 0, 0, prefixErr
		}

		idx++
	}

	return out, srcPos, idx, nil
}

func splitLines(text string) ([]string, bool) {
	if text == "" {
		return nil, false
	}

	trailing := strings.HasSuffix(text, "\n")
	trimmed := strings.TrimSuffix(text, "\n")

	return strings.Split(trimmed, "\n"), trailing
}

func parseHunkHeader(header string) (int, int, int, error) {
	trimmed := strings.TrimPrefix(header, "@@ ")
	rangeSpec, _, found := strings.Cut(trimmed, " @@")
	if !found {
		headerErr := fmt.Errorf("%w: %q", errInvalidPatchHunk, header)
		slog.Error("overlay.patch_header_invalid", slog.Any("error", headerErr))

		return 0, 0, 0, headerErr
	}

	parts := strings.Fields(rangeSpec)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "-") || !strings.HasPrefix(parts[1], "+") {
		headerErr := fmt.Errorf("%w: %q", errInvalidPatchHunk, header)
		slog.Error("overlay.patch_header_invalid", slog.Any("error", headerErr))

		return 0, 0, 0, headerErr
	}

	oldStart, oldCount, err := parseRange(parts[0][1:])
	if err != nil {
		return 0, 0, 0, err
	}

	_, newCount, err := parseRange(parts[1][1:])
	if err != nil {
		return 0, 0, 0, err
	}

	return oldStart, oldCount, newCount, nil
}

func parseRange(spec string) (int, int, error) {
	before, after, hasComma := strings.Cut(spec, ",")
	start, err := strconv.Atoi(before)
	if err != nil {
		startErr := fmt.Errorf("%w: %w", errInvalidPatchHunk, err)
		slog.Error("overlay.patch_range_invalid", slog.Any("error", startErr))

		return 0, 0, startErr
	}

	if !hasComma {
		return start, 1, nil
	}

	count, err := strconv.Atoi(after)
	if err != nil {
		countErr := fmt.Errorf("%w: %w", errInvalidPatchHunk, err)
		slog.Error("overlay.patch_range_invalid", slog.Any("error", countErr))

		return 0, 0, countErr
	}

	return start, count, nil
}
