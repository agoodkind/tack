// Live probes read the FoundationDB backup's most recent restorable point
// independently of object-store records.

package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"goodkind.io/tack/core/telemetry"
)

const (
	// fdbLastCompleteLogLabel identifies the latest restorable mutation log
	// in FoundationDB 7.4.6 status output, for example:
	//   Last complete log version and timestamp        - 100720665, 2026/08/30.01:07:23+0000
	fdbLastCompleteLogLabel = "Last complete log version and timestamp"
	// fdbStatusTimestampLayout parses timestamps in that output.
	fdbStatusTimestampLayout = "2006/01/02.15:04:05-0700"
	// fdbRestorableStatusText matches the complete restorability predicate.
	// FoundationDB 7.4.6 reports "is restorable but continuing to <url>"
	// after the initial snapshot and "is in progress to <url>" before it.
	// Matching only "restorable" would also accept tag names and URLs.
	fdbRestorableStatusText = " is restorable"
	// fdbNotRestorableStatusText excludes explicitly negated restorability.
	fdbNotRestorableStatusText = " is not restorable"
)

// errFDBNoRestorablePoint distinguishes confirmed absence of a restorable
// point from unreadable status.
var errFDBNoRestorablePoint = errors.New("fdbbackup status does not report a restorable backup")

// fdbRestorablePointFromStatus extracts restorable time and version from
// fdbbackup status. The version permits restore after the source cluster can
// no longer convert that time (TACK-468). Log timestamps stop advancing when
// the backup agent stops processing mutation logs.
func fdbRestorablePointFromStatus(ctx context.Context, status string) (fdbRestorablePoint, error) {
	var none fdbRestorablePoint
	lowered := strings.ToLower(status)
	if !strings.Contains(lowered, fdbRestorableStatusText) ||
		strings.Contains(lowered, fdbNotRestorableStatusText) {
		return none, errFDBNoRestorablePoint
	}

	for line := range strings.SplitSeq(status, "\n") {
		if strings.Contains(line, fdbLastCompleteLogLabel) {
			return fdbRestorablePointFromLine(ctx, line)
		}
	}

	return none, &opsError{
		message: fmt.Sprintf("fdbbackup status has no %q line", fdbLastCompleteLogLabel),
	}
}

// fdbRestorablePointFromLine parses "<label> - <version>, <timestamp>" and
// logs malformed values. The caller reports the restorable point as unknown.
func fdbRestorablePointFromLine(ctx context.Context, line string) (fdbRestorablePoint, error) {
	logger := telemetry.L(ctx)
	var none fdbRestorablePoint
	trimmed := strings.TrimSpace(line)
	_, value, found := strings.Cut(line, " - ")
	if !found {
		shapeErr := &opsError{
			message: fmt.Sprintf("fdbbackup status line %q has no value", trimmed),
		}
		logger.WarnContext(
			ctx,
			"backup.staleness.fdb_status_unparseable",
			slog.String("err", shapeErr.Error()),
		)

		return none, shapeErr
	}

	rawVersion, stamp, found := strings.Cut(value, ",")
	if !found {
		shapeErr := &opsError{
			message: fmt.Sprintf("fdbbackup status line %q has no timestamp", trimmed),
		}
		logger.WarnContext(
			ctx,
			"backup.staleness.fdb_status_unparseable",
			slog.String("err", shapeErr.Error()),
		)

		return none, shapeErr
	}

	version, err := strconv.ParseInt(strings.TrimSpace(rawVersion), 10, 64)
	if err != nil {
		wrapped := fmt.Errorf("parse fdbbackup version %q: %w", strings.TrimSpace(rawVersion), err)
		logger.WarnContext(
			ctx,
			"backup.staleness.fdb_status_unparseable",
			slog.String("err", wrapped.Error()),
		)

		return none, wrapped
	}

	timestamp, err := time.Parse(fdbStatusTimestampLayout, strings.TrimSpace(stamp))
	if err != nil {
		wrapped := fmt.Errorf("parse fdbbackup timestamp %q: %w", strings.TrimSpace(stamp), err)
		logger.WarnContext(
			ctx,
			"backup.staleness.fdb_status_unparseable",
			slog.String("err", wrapped.Error()),
		)

		return none, wrapped
	}

	return fdbRestorablePoint{Version: version, At: timestamp.UTC()}, nil
}
