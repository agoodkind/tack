package domain

import "errors"

var (
	// ErrNotFound indicates that the requested record does not exist.
	ErrNotFound = errors.New("not found")
	// ErrAlreadyExists indicates a duplicate record.
	ErrAlreadyExists = errors.New("already exists")
	// ErrConflict indicates conflicting changes.
	ErrConflict = errors.New("conflict")
	// ErrPermissionDenied indicates insufficient access.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrInvalidArgument indicates an invalid input.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrFailedPrecondition indicates an unmet requirement.
	ErrFailedPrecondition = errors.New("failed precondition")
	// ErrUnauthenticated indicates missing or invalid authentication.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrStorageTimeout indicates that a storage read exceeded its transaction
	// timeout. A later attempt can succeed.
	ErrStorageTimeout = errors.New("storage read timed out")
)
