package domain

import "fmt"

// FoundationDBValueLimit is FoundationDB's maximum byte length for a single
// stored value.
const FoundationDBValueLimit = 100_000

// ValueTooLargeError reports that a serialized record exceeds the maximum
// allowed FoundationDB value size.
//
// The error unwraps to [ErrInvalidArgument] so public boundaries classify
// it
// as a recoverable client input error instead of an unexpected server
// error.
//
// Example error text:
//
//	node payload is 104857 bytes, exceeding the 100000-byte limit
type ValueTooLargeError struct {
	RecordKind  string
	ActualBytes int
	LimitBytes  int
}

// Error formats the record kind, byte length when known, and byte limit.
//
// When ActualBytes is positive, Error includes the exact payload byte
// length
// alongside LimitBytes; otherwise it reports only the limit.
//
// Example output text:
//
//	node payload is 104857 bytes, exceeding the 100000-byte limit
func (e *ValueTooLargeError) Error() string {
	kind := e.RecordKind
	if kind == "" {
		kind = "value"
	}

	if e.ActualBytes > 0 {
		return fmt.Sprintf(
			"%s payload is %d bytes, exceeding the %d-byte limit",
			kind,
			e.ActualBytes,
			e.LimitBytes,
		)
	}

	return fmt.Sprintf("%s payload exceeds the %d-byte limit", kind, e.LimitBytes)
}

// Unwrap returns [ErrInvalidArgument] so [errors.Is] matches invalid input.
//
// Callers that classify domain errors treat an oversized value as a
// recoverable client mistake rather than an unexpected server failure.
//
// Example wrapped sentinel text:
//
//	invalid argument
func (e *ValueTooLargeError) Unwrap() error {
	return ErrInvalidArgument
}

// CheckValueSize validates that actualBytes does not exceed
// [FoundationDBValueLimit] for recordKind.
//
// It returns nil when actualBytes is within the limit and a
// [*ValueTooLargeError] otherwise.
//
// Example returned error layout:
//
//	{"RecordKind": "node", "ActualBytes": 100001, "LimitBytes": 100000}
func CheckValueSize(recordKind string, actualBytes int) error {
	if actualBytes <= FoundationDBValueLimit {
		return nil
	}

	return &ValueTooLargeError{
		RecordKind:  recordKind,
		ActualBytes: actualBytes,
		LimitBytes:  FoundationDBValueLimit,
	}
}
