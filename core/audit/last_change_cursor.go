package audit

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// HistoryPosition identifies the last row of a node history page.
type HistoryPosition struct {
	EventTime time.Time
	Seq       int64
	EventID   uuid.UUID
}

// historyCursorParts is the number of separated parts in a decoded history
// cursor: the event time, the sequence number, and the event ID.
const historyCursorParts = 3

// MarshalHistoryCursor encodes a node history position.
//
// The cursor stores the time, sequence number and event ID in that order.
//
// Example:
//
//	HistoryPosition{Seq: 42}
func MarshalHistoryCursor(position HistoryPosition) string {
	raw := strings.Join(
		[]string{
			position.EventTime.UTC().Format(time.RFC3339Nano),
			strconv.FormatInt(position.Seq, 10),
			position.EventID.String(),
		},
		queryCursorSeparator,
	)

	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// UnmarshalHistoryCursor decodes a node history position.
//
// The decoder checks each field before the reader resumes the query.
//
// Example:
//
//	HistoryPosition{Seq: 42}
func UnmarshalHistoryCursor(ctx context.Context, cursor string) (HistoryPosition, error) {
	var position HistoryPosition
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.history_cursor.invalid",
			slog.String("part", "encoding"),
			slog.String("err", err.Error()),
		)

		return position, fmt.Errorf("decode the history cursor: %w", err)
	}

	parts := strings.Split(string(raw), queryCursorSeparator)
	if len(parts) != historyCursorParts {
		slog.ErrorContext(
			ctx,
			"audit.history_cursor.invalid",
			slog.String("part", "shape"),
			slog.String("err", errHistoryCursor.Error()),
		)

		return position, errHistoryCursor
	}

	eventTime, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.history_cursor.invalid",
			slog.String("part", "time"),
			slog.String("err", err.Error()),
		)

		return position, fmt.Errorf("history cursor time: %w", err)
	}

	seq, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.history_cursor.invalid",
			slog.String("part", "seq"),
			slog.String("err", err.Error()),
		)

		return position, fmt.Errorf("history cursor Seq: %w", err)
	}

	eventID, err := uuid.Parse(parts[2])
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.history_cursor.invalid",
			slog.String("part", "event_id"),
			slog.String("err", err.Error()),
		)

		return position, fmt.Errorf("history cursor event id: %w", err)
	}

	return HistoryPosition{EventTime: eventTime, Seq: seq, EventID: eventID}, nil
}
