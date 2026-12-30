package audit

// Outcome identifies the result of an operation.
type Outcome string

const (
	// OutcomeOK marks a successful operation.
	OutcomeOK Outcome = "ok"
	// OutcomeError marks a failed operation.
	OutcomeError Outcome = "error"
	// OutcomeAttempted records access before execution.
	OutcomeAttempted Outcome = "attempted"
	// OutcomePending marks intent rows before the writer records an outcome.
	OutcomePending Outcome = "pending"
	// OutcomeUnrecorded marks rows from before the ledger stored outcomes.
	// Readers return it, but writers never store it. It does not imply success.
	OutcomeUnrecorded Outcome = "unrecorded"

	// OutcomeCompleted is a format 2 terminal outcome when an operation
	// finished. For a read, the read prepared its result.
	OutcomeCompleted Outcome = "completed"
	// OutcomeRefused is a format 2 terminal outcome when Tack rejected a request
	// before the operation ran. Authentication or authorization failure can
	// cause this rejection.
	OutcomeRefused Outcome = "refused"
	// OutcomeFailed is a format 2 terminal outcome when an operation stopped
	// and did not commit any effects.
	OutcomeFailed Outcome = "failed"
	// OutcomePartiallyCompleted is a format 2 terminal outcome when an operation
	// stopped after some of its steps committed.
	OutcomePartiallyCompleted Outcome = "partially_completed"
	// OutcomeIncomplete is a format 2 terminal outcome when the available
	// evidence cannot establish whether the operation finished.
	OutcomeIncomplete Outcome = "incomplete"
)

// EventError records the failure code and message.
type EventError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
