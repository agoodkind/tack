package foundationdb

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
)

// maxRecordedRetryCodes bounds the retried FoundationDB error codes that
// one session transaction failure log lists.
const maxRecordedRetryCodes = 8

const transactionTooOld = 1007

// sessionAttempts records the attempts of one session transaction for its
// failure log.
type sessionAttempts struct {
	source       clock.Clock
	created      time.Time
	attemptStart time.Time
	count        int
	retriedCodes []int
	omittedCodes int
}

func newSessionAttempts(source clock.Clock) *sessionAttempts {
	now := source.Now()

	return &sessionAttempts{
		source:       source,
		created:      now,
		attemptStart: now,
		count:        0,
		retriedCodes: nil,
		omittedCodes: 0,
	}
}

// transactSession runs apply and commits its changes, retrying retryable
// FoundationDB errors. Each attempt uses source to measure the time
// remaining until the context deadline and bounds its timeout by that time.
// Expected session outcomes return without an error log. A failure log
// reports the attempts, elapsed times, and retried error codes.
func transactSession(
	ctx context.Context,
	database fdb.Database,
	source clock.Clock,
	operation string,
	sessionID uuid.UUID,
	apply func(fdb.Transaction) error,
) error {
	transaction, err := database.CreateTransaction()
	if err != nil {
		return sessionFailure(ctx, operation, sessionID, err)
	}
	defer transaction.Cancel()
	defer forgetSession(transaction)
	attempts := newSessionAttempts(source)
	uncertain := false

	for {
		if err := ctx.Err(); err != nil {
			if attempts.count == 0 {
				err = sessionNotStartedError{err: err}
			}

			return sessionFailure(
				ctx,
				operation,
				sessionID,
				markCommitUncertain(err, uncertain),
				attempts.attributes()...,
			)
		}

		attempts.begin()
		timeout := searchTransactionTimeout
		if deadline, exists := ctx.Deadline(); exists {
			timeout = max(time.Millisecond, min(timeout, deadline.Sub(source.Now())))
		}

		if err := transaction.Options().SetTimeout(
			max(int64(timeout/time.Millisecond), 1),
		); err != nil {
			return sessionFailure(
				ctx,
				operation,
				sessionID,
				markCommitUncertain(err, uncertain),
				attempts.attributes()...,
			)
		}

		err := applySession(transaction, apply)
		if err == nil {
			err = transaction.Commit().Get()
			uncertain = uncertain || commitMayHaveApplied(err)
		}

		reportSession(transaction, operation, sessionID, err)
		if err == nil {
			return nil
		}

		if isSessionOutcome(err) {
			return sessionStepError{
				operation: operation + " for session " + sessionID.String(),
				err:       markCommitUncertain(err, uncertain),
			}
		}

		var databaseError fdb.Error
		if !errors.As(err, &databaseError) {
			return sessionFailure(
				ctx,
				operation,
				sessionID,
				markCommitUncertain(err, uncertain),
				attempts.attributes()...,
			)
		}

		if retryError := transaction.OnError(databaseError).Get(); retryError != nil {
			return sessionFailure(
				ctx,
				operation,
				sessionID,
				markCommitUncertain(retryError, uncertain),
				attempts.attributes()...,
			)
		}

		attempts.retried(databaseError.Code)
	}
}

// commitUncertainError marks a session transaction failure after a submitted
// commit that could have applied. It preserves the text of err.
type commitUncertainError struct{ err error }

func (e commitUncertainError) Error() string { return e.err.Error() }

func (e commitUncertainError) Unwrap() error { return e.err }

// begin starts one attempt.
func (a *sessionAttempts) begin() {
	a.attemptStart = a.source.Now()
	a.count++
}

// retried records the FoundationDB error code of an attempt that the retry
// loop retries. It keeps the first maxRecordedRetryCodes codes and counts
// the rest.
func (a *sessionAttempts) retried(code int) {
	if len(a.retriedCodes) >= maxRecordedRetryCodes {
		a.omittedCodes++

		return
	}

	a.retriedCodes = append(a.retriedCodes, code)
}

// attributes returns the failure log attributes of the attempts.
func (a *sessionAttempts) attributes() []slog.Attr {
	now := a.source.Now()

	codes := make([]string, 0, len(a.retriedCodes))
	for _, code := range a.retriedCodes {
		codes = append(codes, strconv.Itoa(code))
	}

	return []slog.Attr{
		slog.Int("attempts", a.count),
		slog.Duration("transaction_elapsed", now.Sub(a.created)),
		slog.Duration("last_attempt_elapsed", now.Sub(a.attemptStart)),
		slog.String("retried_error_codes", strings.Join(codes, ",")),
		slog.Int("retried_error_codes_omitted", a.omittedCodes),
	}
}
