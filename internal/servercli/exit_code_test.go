package servercli

import (
	"errors"
	"fmt"
	"testing"
)

type operatorCodedError struct {
	code int
	err  error
}

func (e *operatorCodedError) Error() string           { return e.err.Error() }
func (e *operatorCodedError) Unwrap() error           { return e.err }
func (e *operatorCodedError) OperatorExitStatus() int { return e.code }

// TestExitCodeOfDistinguishesOperatorExitStatus checks that an error
// implementing OperatorExitStatus determines the process exit code, while
// ordinary errors and child process ExitCode errors exit 1.
func TestExitCodeOfDistinguishesOperatorExitStatus(t *testing.T) {
	codedFailure := &operatorCodedError{
		code: 3,
		err:  errors.New("put object tack-backups/backup-status/rehearsal.json: StatusCode: 500"),
	}
	if got := exitCodeOf(codedFailure); got != 3 {
		t.Fatalf("coded failure exit code = %d, want 3", got)
	}

	if got := exitCodeOf(fmt.Errorf("audited: %w", codedFailure)); got != 3 {
		t.Fatalf("a wrapped coded failure must keep its exit code, got %d", got)
	}

	ordinary := errors.New("command failed")
	if got := exitCodeOf(ordinary); got != 1 {
		t.Fatalf("ordinary failure exit code = %d, want 1", got)
	}

	// A child process exit status must not select an operator exit code.
	childExit := &childExitError{code: 3}
	if got := exitCodeOf(fmt.Errorf("run child: %w", childExit)); got != 1 {
		t.Fatalf("process exit code = %d for a child error, want 1", got)
	}
}

// childExitError implements the child process ExitCode contract without
// starting a process.
type childExitError struct {
	code int
}

func (e *childExitError) Error() string { return "exit status 3" }
func (e *childExitError) ExitCode() int { return e.code }
