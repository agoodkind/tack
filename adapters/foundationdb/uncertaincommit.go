package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// commitMayHaveApplied reports whether a commit error leaves the commit
// result unknown. It returns false for a nil error and for FoundationDB
// errors 1020 and 1007, which indicate that the commit did not apply. It
// returns true for every other error.
func commitMayHaveApplied(err error) bool {
	var databaseError fdb.Error
	if err == nil {
		return false
	}

	if !errors.As(err, &databaseError) {
		return true
	}

	return databaseError.Code != transactionNotCommitted && databaseError.Code != transactionTooOld
}

func markCommitUncertain(err error, uncertain bool) error {
	if uncertain {
		return commitUncertainError{err: err}
	}

	return err
}

// searchTimeoutError represents a public search read or session operation
// that ended with FoundationDB error 1031 or at its context deadline. It
// preserves the text of err and wraps [searchdomain.ErrEngineUnavailable].
type searchTimeoutError struct{ err error }

func (e searchTimeoutError) Error() string { return e.err.Error() }

func (e searchTimeoutError) Unwrap() []error {
	return []error{e.err, searchdomain.ErrEngineUnavailable}
}

// classifySearchTimeout returns err as a searchTimeoutError when err wraps
// FoundationDB error 1031 or [context.DeadlineExceeded]. It returns every
// other err unchanged. It returns [context.Canceled] unchanged because the
// caller stopped waiting.
func classifySearchTimeout(err error) error {
	var databaseError fdb.Error
	timedOut := errors.As(err, &databaseError) && databaseError.Code == transactionTimedOut
	if timedOut || errors.Is(err, context.DeadlineExceeded) {
		return searchTimeoutError{err: err}
	}

	return err
}

// sessionFailure logs and wraps one session storage failure with the
// operation name and the session ID. It logs details in the transaction
// group, which the log omits when details is empty. A failure with
// FoundationDB error 1031 or [context.DeadlineExceeded] also wraps
// [searchdomain.ErrEngineUnavailable].
func sessionFailure(
	ctx context.Context,
	operation string,
	sessionID uuid.UUID,
	err error,
	details ...slog.Attr,
) error {
	wrapped := fmt.Errorf("%s for session %s: %w", operation, sessionID, classifySearchTimeout(err))
	slog.ErrorContext(
		ctx,
		"search.session.storage_failed",
		slog.String("err", wrapped.Error()),
		slog.String("operation", operation),
		slog.String("query_fingerprint", logFingerprint(sessionID)),
		slog.Any("transaction", slog.GroupValue(details...)),
	)

	return wrapped
}
