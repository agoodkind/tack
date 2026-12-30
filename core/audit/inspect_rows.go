package audit

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
)

// scanBundleRows computes the file digest, checks each decoded row, and
// retains only chain links rather than complete rows.
func scanBundleRows(
	dir string,
	eventsName string,
	report *VerifyReport,
	manifest ExportManifest,
) ([]chainLink, error) {
	path := filepath.Join(dir, eventsName)
	file, err := openBundleRowsFile(path)
	if err != nil {
		slog.Error(
			"audit.verify.events_read_failed",
			slog.String("dir", dir),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("verify jsonl: %w", err)
	}

	defer func() { _ = file.Close() }()

	hasher := sha256.New()
	const bufferSize = 1 << 20
	reader := bufio.NewReaderSize(io.TeeReader(file, hasher), bufferSize)
	dec := json.NewDecoder(reader)
	// Reject unknown keys instead of hiding injected fields during re-encoding.
	dec.DisallowUnknownFields()

	// Allocate from actual rows, never an untrusted manifest count.
	links := make([]chainLink, 0)

	for {
		var row Row
		err := dec.Decode(&row)
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			slog.Error(
				"audit.verify.row_decode_failed",
				slog.String("dir", dir),
				slog.Int("line", len(links)+1),
				slog.String("err", err.Error()),
			)

			return nil, fmt.Errorf("verify decode %s line %d: %w", eventsName, len(links)+1, err)
		}

		report.RowsScanned++
		// Require each row's org column to match the manifest independently
		// of its hash; a foreign row can have a valid hash for its own org.
		if row.OrgID != manifest.OrgID {
			report.ChainBreaks = append(
				report.ChainBreaks,
				fmt.Sprintf(
					"row %s belongs to org %s, not the manifest's %s",
					row.EventID,
					row.OrgID,
					manifest.OrgID,
				),
			)
		}

		matched, reason, err := CheckRowHash(row)
		if err != nil {
			return nil, err
		}

		if manifestReason := manifestViolation(row); matched && manifestReason != "" {
			matched, reason = false, manifestReason
		}

		if matched {
			report.HashMatches++
		} else {
			report.ChainBreaks = append(
				report.ChainBreaks,
				fmt.Sprintf("row %s %s", row.EventID, reason),
			)
		}

		links = append(links, newChainLink(row))
	}

	// Include trailing bytes such as newlines in the file digest after JSON
	// decoding.
	if _, err := io.Copy(io.Discard, reader); err != nil {
		slog.Error(
			"audit.verify.events_drain_failed",
			slog.String("dir", dir),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("verify drain %s: %w", eventsName, err)
	}

	report.FileSHA256OK = hex.EncodeToString(hasher.Sum(nil)) == manifest.FileSHA256

	return links, nil
}
