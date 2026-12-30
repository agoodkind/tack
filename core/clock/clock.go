// Package clock is the single permitted home for direct wall-time
// calls. Every other package reads time through the package-level
// [Now] and [Since] helpers instead of importing [time.Now] or
// [time.Since] directly. Tests substitute the wall clock through the
// active [Clock]. The staticcheck-extra time_now_outside_clock analyzer
// enforces this so production call sites stay testable.
package clock

import "time"

// Clock abstracts wall-time reads so tests can substitute a fake
// implementation without touching production call sites.
type Clock interface {
	Now() time.Time
	Since(t time.Time) time.Duration
}

// Wall is the production clock. It forwards to the stdlib time
// package and is the only call site in the repo permitted to do so.
type Wall struct{}

// Now returns the current wall time.
//
// Wall reads the system clock even when tests replace the active clock.
//
//	2026-03-01T12:00:00Z
func (Wall) Now() time.Time { return time.Now() }

// Since returns the duration elapsed since t, computed against the current
// wall time.
//
// A timestamp two seconds in the past gives a positive duration.
//
//	2s
func (Wall) Since(t time.Time) time.Duration { return time.Since(t) }

// current is the process-wide clock backing the package-level [Now]
// and [Since] helpers. Production code reads through Now and Since.
var current Clock = Wall{}

// Now returns the current wall time from the active clock.
//
// A fixed clock returns its configured instant.
//
//	2026-03-01T12:00:00Z
func Now() time.Time { return current.Now() }

// Since returns the duration elapsed since t against the active clock.
//
// A clock three seconds ahead of the start gives this duration.
//
//	3s
func Since(t time.Time) time.Duration { return current.Since(t) }
