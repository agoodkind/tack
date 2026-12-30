package audit

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultQueryPageLimit is the page size when the caller omits a limit.
	DefaultQueryPageLimit = 100
	// MaxQueryPageLimit caps one page; larger requests use this limit.
	MaxQueryPageLimit = 1000

	// queryCursorSeparator separates fields in a paging cursor.
	queryCursorSeparator = "|"
)

// Page contains ledger rows and a resume cursor when the page fills.
type Page struct {
	Rows []Row
	// NextCursor is opaque to callers; pass it to QueryPage for the next page.
	NextCursor string
}

// MarshalQueryCursor encodes the (event_time, seq) resume position in the
// shared paging cursor format.
//
// The time and sequence identify the position together.
//
//	event_time, seq
func MarshalQueryCursor(eventTime time.Time, seq int64) string {
	raw := eventTime.UTC().Format(time.RFC3339Nano) + queryCursorSeparator + strconv.FormatInt(
		seq,
		10,
	)

	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// UnmarshalQueryCursor decodes MarshalQueryCursor output and logs the
// specific encoding, shape, time, or sequence error before returning a
// rejection.
//
// The caller resumes from the decoded pair.
//
//	event_time, seq
func UnmarshalQueryCursor(ctx context.Context, cursor string) (time.Time, int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		slog.WarnContext(
			ctx,
			"audit.query_cursor.invalid",
			slog.String("part", "encoding"),
			slog.String("err", err.Error()),
		)

		return time.Time{}, 0, fmt.Errorf("decode cursor: %w", err)
	}

	timePart, seqPart, ok := strings.Cut(string(raw), queryCursorSeparator)
	if !ok {
		slog.WarnContext(ctx, "audit.query_cursor.invalid", slog.String("part", "shape"))

		return time.Time{}, 0, errCursorIsNotANextCursorFromAPreviousPage
	}

	beforeTime, err := time.Parse(time.RFC3339Nano, timePart)
	if err != nil {
		slog.WarnContext(
			ctx,
			"audit.query_cursor.invalid",
			slog.String("part", "time"),
			slog.String("err", err.Error()),
		)

		return time.Time{}, 0, fmt.Errorf("cursor time: %w", err)
	}

	beforeSeq, err := strconv.ParseInt(seqPart, 10, 64)
	if err != nil {
		slog.WarnContext(
			ctx,
			"audit.query_cursor.invalid",
			slog.String("part", "seq"),
			slog.String("err", err.Error()),
		)

		return time.Time{}, 0, fmt.Errorf("cursor seq: %w", err)
	}

	return beforeTime, beforeSeq, nil
}
