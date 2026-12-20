// Package opsoutbox reads the TiDB operator outbox, audit.pending_events, for
// tests. It sits outside package testenv because the audit package's own tests
// import testenv, and an audit import there would form an import cycle.
package opsoutbox

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/testenv"
)

// eventsStatement reads the events that match a [Filter]. Each condition
// passes every row when its parameter is empty or null.
const eventsStatement = `
	SELECT event FROM audit.pending_events
	 WHERE (? = '' OR JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.verb')) = ?)
	   AND (? = '' OR JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), ?)) = ?)
	   AND (? IS NULL OR created_at >= ?)
	 ORDER BY created_at, event_id`

// Filter selects audit.pending_events entries. A zero field adds no condition.
type Filter struct {
	// Verb matches the event's verb.
	Verb audit.Verb `exhaustruct:"optional"`
	// Path and Value match the event text at the JSON path Path. An empty
	// Path adds no condition.
	Path  []string `exhaustruct:"optional"`
	Value string   `exhaustruct:"optional"`
	// Since matches events created at or after it.
	Since time.Time `exhaustruct:"optional"`
}

// JSONPath converts a slice of JSON object keys into a MySQL/TiDB JSON path.
//
// An empty slice returns an empty string so callers can distinguish an omitted
// path condition from a populated one.
//
// Example:
//
//	path := opsoutbox.JSONPath([]string{"context", "reason"})
//	fmt.Println(path) // $.context.reason
func JSONPath(path []string) string {
	if len(path) == 0 {
		return ""
	}

	var builder strings.Builder
	builder.WriteByte('$')

	for _, segment := range path {
		builder.WriteByte('.')
		builder.WriteString(segment)
	}

	return builder.String()
}

// Events reads the audit.pending_events entries that match filter, ordered by
// creation time and event ID. Any read or decode error fails the test.
func Events(t testenv.T, pool *sql.DB, filter Filter) []audit.Event {
	t.Helper()

	var since *time.Time
	if !filter.Since.IsZero() {
		utc := filter.Since.UTC()
		since = &utc
	}

	verb := string(filter.Verb)
	jsonPath := JSONPath(filter.Path)

	rows, err := pool.QueryContext(
		t.Context(),
		eventsStatement,
		verb,
		verb,
		jsonPath,
		jsonPath,
		filter.Value,
		since,
		since,
	)
	if err != nil {
		failRead(t, "query", err)
	}

	defer func() { _ = rows.Close() }()

	events := make([]audit.Event, 0)

	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			failRead(t, "scan row", err)
		}

		var event audit.Event
		if err := json.Unmarshal(body, &event); err != nil {
			_, _ = fmt.Fprintf(t.Output(), "opsoutbox: decode the event %s: %v\n", body, err)
			t.FailNow()
		}

		events = append(events, event)
	}

	if err := rows.Err(); err != nil {
		failRead(t, "iterate rows", err)
	}

	return events
}

// failRead writes the failed step of an audit.pending_events read and fails
// the test.
func failRead(t testenv.T, step string, err error) {
	t.Helper()
	_, _ = fmt.Fprintf(t.Output(), "opsoutbox: read audit.pending_events (%s): %v\n", step, err)
	t.FailNow()
}
