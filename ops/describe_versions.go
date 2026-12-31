package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

var (
	errFDBVersion        = errors.New("fdbbackup describe line does not contain a positive version")
	errFDBMissingBound   = errors.New("fdbbackup describe does not include a bound line")
	errFDBNotRestorable  = errors.New("fdbbackup describe does not report the backup as restorable")
	errFDBInvertedWindow = errors.New("fdbbackup describe reports an inverted restorable window")
)

const (
	// fdbBackupMarkerPrefix is the S3 prefix where FoundationDB blobstore
	// writes zero-byte marker objects for each backup name.
	fdbBackupMarkerPrefix = "backups/"
	// fdbbackup 7.4.6 prints these bounds with or without --version-timestamps:
	//   MinRestorableVersion:    100720665 (...)
	//   MaxRestorableVersion:    100731044 (...)
	fdbDescribeMinLabel = "MinRestorableVersion:"
	fdbDescribeMaxLabel = "MaxRestorableVersion:"
	// fdbDescribeRestorableTrue confirms that the backup supports a restore.
	fdbDescribeRestorableTrue = "Restorable: true"
)

// describeReportsRestorable matches the complete Restorable: true line.
// It does not accept matching text within the destination URL.
func describeReportsRestorable(describe string) bool {
	for line := range strings.SplitSeq(describe, "\n") {
		if strings.TrimSpace(line) == fdbDescribeRestorableTrue {
			return true
		}
	}

	return false
}

// fdbRestorableVersions is the version range from fdbbackup describe without
// --version-timestamps.
type fdbRestorableVersions struct {
	MinVersion int64 `json:"min_version"`
	MaxVersion int64 `json:"max_version"`
}

// fdbRestorableVersionsFromDescribe reads version bounds without
// --version-timestamps. That flag converts every snapshot version in one
// transaction, which FoundationDB aborts for backups with hundreds of snapshots
// (TACK-609). Do not log raw output: it includes blobstore credentials.
func fdbRestorableVersionsFromDescribe(describe string) (fdbRestorableVersions, error) {
	if !describeReportsRestorable(describe) {
		return fdbRestorableVersions{}, errFDBNotRestorable
	}

	minVersion, err := fdbDescribeVersion(describe, fdbDescribeMinLabel)
	if err != nil {
		return fdbRestorableVersions{}, err
	}

	maxVersion, err := fdbDescribeVersion(describe, fdbDescribeMaxLabel)
	if err != nil {
		return fdbRestorableVersions{}, err
	}

	if maxVersion < minVersion {
		wrapped := fmt.Errorf("%w %d .. %d", errFDBInvertedWindow, minVersion, maxVersion)
		slog.Error(
			"ops.fdb_describe.inverted_window",
			slog.Int64("min_version", minVersion),
			slog.Int64("max_version", maxVersion),
			slog.String("err", wrapped.Error()),
		)

		return fdbRestorableVersions{}, wrapped
	}

	return fdbRestorableVersions{MinVersion: minVersion, MaxVersion: maxVersion}, nil
}

// fdbDescribeVersion reads the integer before the parenthesis on a line.
// Without --version-timestamps, fdbbackup prints a relative value such as
// "(maxLogEnd -0.53 days)" or "(unknown)" after the version.
func fdbDescribeVersion(describe string, label string) (int64, error) {
	bound := fdbVersionBound{label: label, value: 0}
	err := bound.UnmarshalText([]byte(describe))

	return bound.value, err
}

// fdbBackupNames removes marker prefixes without changing listing order.
func fdbBackupNames(markers []string) []string {
	names := make([]string, 0, len(markers))
	for _, marker := range markers {
		names = append(names, strings.TrimPrefix(marker, fdbBackupMarkerPrefix))
	}

	return names
}
