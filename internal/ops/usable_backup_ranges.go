package ops

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

func retentionFDBWindows(
	ctx context.Context,
	cfg *config.Config,
	names []string,
	activeName string,
) (map[string]fdbRestorableVersions, error) {
	windows := make(map[string]fdbRestorableVersions, len(names))
	for _, name := range names {
		if _, err := time.Parse("20060102T150405Z", name); err != nil {
			return nil, &opsError{
				message: fmt.Sprintf(
					"FoundationDB backup marker %q is not a timestamp run identifier",
					name,
				),
			}
		}

		window, err := retentionFDBWindow(ctx, cfg, name)
		if err != nil {
			return nil, err
		}

		windows[name] = window
	}

	if activeName != "" {
		if _, exists := windows[activeName]; !exists {
			return nil, &opsError{
				message: fmt.Sprintf(
					"active FoundationDB backup %q does not have a discovered marker",
					activeName,
				),
			}
		}
	}

	return windows, nil
}

// retentionFDBHasSurvivor reports whether a backup newer than name has a
// window that contains cutoffVersion and a native dry run that restores it at
// the exact cutoff.
func retentionFDBHasSurvivor(
	ctx context.Context,
	cfg *config.Config,
	name string,
	cutoff time.Time,
	cutoffVersion int64,
	windows map[string]fdbRestorableVersions,
) (bool, error) {
	for otherName, otherWindow := range windows {
		if otherName <= name || otherWindow.MinVersion > cutoffVersion ||
			otherWindow.MaxVersion < cutoffVersion {
			continue
		}

		destination, err := fdbBlobstoreURL(cfg, otherName)
		if err != nil {
			return false, err
		}

		if _, err := retentionFDBRetainedVersion(ctx, cfg, destination, cutoff); err != nil {
			return false, err
		}

		return true, nil
	}

	return false, nil
}

// fdbClosedBackupStatuses lists the lowercase phrases of fdbbackup status
// output that report a closed backup or no backup.
var fdbClosedBackupStatuses = []string{"completed", "no previous backups", "aborted"}

// readRetentionFDBActiveName runs fdbbackup status and returns the run
// identifier of the active backup. It returns an empty name when the status
// reports a closed backup or no backup, and an error for any other status.
func readRetentionFDBActiveName(ctx context.Context, cfg *config.Config) (string, error) {
	status, err := retentionFDBCommand(ctx, cfg, retentionFDBStatus)
	if err != nil {
		return "", err
	}

	active, err := fdbBackupActiveFromStatus(cfg, status)
	if err != nil {
		wrapped := fmt.Errorf("identify active FoundationDB backup: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"backup.retention.fdb.identity_failed",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	if !active {
		lower := strings.ToLower(status)
		closed := slices.ContainsFunc(
			fdbClosedBackupStatuses,
			func(phrase string) bool { return strings.Contains(lower, phrase) },
		)
		if !closed {
			return "", errFoundationDBStatusDoesNotEstablishAnActiveOr
		}

		return "", nil
	}

	backupURL, _ := fdbBackupURLFromStatus(status)
	parsed, err := url.Parse(backupURL)
	if err != nil {
		return "", errParseActiveFoundationDBBackupIdentity
	}

	name := strings.TrimPrefix(parsed.Path, "/")
	if _, err := time.Parse("20060102T150405Z", name); err != nil {
		return "", errActiveFoundationDBBackupDoesNotIdentifyATimestamp
	}

	return name, nil
}

// retentionFDBWindow reads the restorable versions of backup name. It runs
// describe without --version-timestamps, because that flag fails on a backup
// with hundreds of snapshots (TACK-609).
func retentionFDBWindow(
	ctx context.Context,
	cfg *config.Config,
	name string,
) (fdbRestorableVersions, error) {
	destination, err := fdbBlobstoreURL(cfg, name)
	if err != nil {
		return fdbRestorableVersions{}, err
	}

	output, err := retentionFDBCommand(ctx, cfg, retentionFDBDescribe, "-d", destination)
	if err != nil {
		return fdbRestorableVersions{}, err
	}

	window, err := fdbRestorableVersionsFromDescribe(output)
	if err != nil {
		wrapped := fmt.Errorf("read FoundationDB backup %s window: %w", name, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"backup.retention.fdb.window_failed",
			slog.String("name", name),
			slog.String("err", wrapped.Error()),
		)

		return fdbRestorableVersions{}, wrapped
	}

	return window, nil
}
