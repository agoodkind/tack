// FoundationDB restore-version validates the requested target time against
// the engine's timestamp format.

package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// fdbTimestampArgForm quotes the format from `fdbrestore --help` on
// FoundationDB 7.4.6. The format does not support fractional seconds.
const fdbTimestampArgForm = "YYYY/MM/DD.HH:MI:SS[+/-]HHMM"

var errFDBTargetTimeFormat = errors.New(
	"restore target time is not a valid timestamp; write it as RFC 3339 " +
		"(2026-08-30T01:07:23Z) or in FoundationDB's own form (2026/08/30.01:07:23+0000)",
)

// parseFDBTargetTime accepts RFC 3339 or the FoundationDB status timestamp
// format. Both require an explicit UTC offset.
func parseFDBTargetTime(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, fdbStatusTimestampLayout} {
		parsedTime, parseErr := time.Parse(layout, value)
		if parseErr != nil {
			continue
		}

		if _, err := fdbRestoreTimestampArg(parsedTime); err != nil {
			return time.Time{}, err
		}

		return parsedTime, nil
	}

	wrapped := fmt.Errorf("restore target time %q: %w", value, errFDBTargetTimeFormat)
	slog.Error("ops.fdb_target_time.invalid", slog.String("err", wrapped.Error()))

	return time.Time{}, wrapped
}

// fdbRestoreTimestampArg renders a whole-second target for --timestamp.
// [time.Parse] accepts fractional seconds even when the layout omits them.
// Rejecting fractions prevents rounding down to an earlier restore time.
func fdbRestoreTimestampArg(targetTime time.Time) (string, error) {
	if targetTime.Nanosecond() != 0 {
		return "", fractionalRestoreTargetError{
			Target: targetTime.UTC().Format(time.RFC3339Nano),
			Format: fdbTimestampArgForm,
			Before: formatFDBTime(targetTime),
		}
	}

	return formatFDBTime(targetTime), nil
}

// formatFDBTime renders a FoundationDB timestamp in UTC for consistent logs
// and errors across hosts.
func formatFDBTime(targetTime time.Time) string {
	return targetTime.UTC().Format(fdbStatusTimestampLayout)
}

type fractionalRestoreTargetError struct {
	Target string
	Format string
	Before string
}

func (failure fractionalRestoreTargetError) Error() string {
	return fmt.Sprintf(
		"restore target %s includes a fraction of a second, which FoundationDB's "+
			"--timestamp form %s cannot express: use a whole second, and note that %s is the "+
			"whole second before the moment given",
		failure.Target,
		failure.Format,
		failure.Before,
	)
}
