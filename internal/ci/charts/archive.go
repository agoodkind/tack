package charts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
)

const expectedChecksumLen = 1

var (
	errArchiveChecksum = errors.New("packaged chart archive SHA-256 mismatch")
	errChecksumCount   = errors.New("chart checksum file must contain exactly one entry")
)

func readVerifiedArchive(root *os.Root, chartName string) (string, []byte, error) {
	checksumBytes, err := root.ReadFile(chartName + shaFileExtension)
	if err != nil {
		slog.Error(
			"charts.checksum_read_failed",
			slog.String("chart", chartName),
			slog.Any("error", err),
		)

		return "", nil, fmt.Errorf("read checksum for %s: %w", chartName, err)
	}

	entries, err := ParseChecksums(string(checksumBytes))
	if err != nil {
		return "", nil, err
	}

	if len(entries) != expectedChecksumLen {
		countErr := fmt.Errorf("%w: %s had %d entries", errChecksumCount, chartName, len(entries))
		slog.Error(
			"charts.checksum_count_invalid",
			slog.String("chart", chartName),
			slog.Any("error", countErr),
		)

		return "", nil, countErr
	}

	entry := entries[0]
	archiveBytes, err := root.ReadFile(entry.FileName)
	if err != nil {
		slog.Error(
			"charts.archive_read_failed",
			slog.String("archive", entry.FileName),
			slog.Any("error", err),
		)

		return "", nil, fmt.Errorf("read archive %s: %w", entry.FileName, err)
	}

	sum := sha256.Sum256(archiveBytes)
	if actual := hex.EncodeToString(sum[:]); actual != entry.Digest {
		digestErr := fmt.Errorf(
			"%w: %s got %s, expected %s",
			errArchiveChecksum,
			entry.FileName,
			actual,
			entry.Digest,
		)
		slog.Error(
			"charts.archive_checksum_mismatch",
			slog.String("archive", entry.FileName),
			slog.Any("error", digestErr),
		)

		return "", nil, digestErr
	}

	return entry.FileName, archiveBytes, nil
}
