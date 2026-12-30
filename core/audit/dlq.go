package audit

import "time"

// DeadLetter is one row of the dead-letter table as an operator reads it.
type DeadLetter struct {
	Key           DeadLetterKey
	ReceivedAt    time.Time
	Payload       []byte
	Error         string
	AttemptCount  int
	LastAttemptAt *time.Time
}

// DeadLetterSummary counts the rows sharing one failure text.
type DeadLetterSummary struct {
	Error  string
	Count  int
	Oldest time.Time
	Newest time.Time
}
