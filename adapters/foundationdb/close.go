package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// maxSessionCleanupKeys bounds the child records one cleanup slice deletes.
const maxSessionCleanupKeys = 100

// expirySessionIDPosition is the tuple position of the session ID in an
// expiry key: (family, minute, bucket, session).
const expirySessionIDPosition = 3

// BeginCleanup marks a session closing and removes its access-version
// entry.
//
// The cleanup worker can then delete child records in batches.
//
//   - A closing session loses its access version entry.
func (s *SearchSessionStore) BeginCleanup(ctx context.Context, sessionID uuid.UUID) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.begin_cleanup")(&operationErr)
	operationErr = s.beginCleanup(ctx, sessionID)

	return operationErr
}

// CleanupSlice deletes up to limit child records of a closing session in
// key order in one transaction.
//
// If a query token run starts within the first limit records, it also
// deletes the rest of that run. If it deletes fewer than limit child
// records, it also deletes the header and the expiry, presence, and version
// presence keys. It reports whether the session is gone and logs
// search.session.deleted only when this call removes the header.
//
//   - A limit of 4 permits at most 4 child deletions.
func (s *SearchSessionStore) CleanupSlice(
	ctx context.Context,
	sessionID uuid.UUID,
	limit int,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.cleanup")(&operationErr)
	done, operationErr := s.cleanupSlice(ctx, sessionID, limit)

	return done, operationErr
}

func (s *SearchSessionStore) beginCleanup(ctx context.Context, sessionID uuid.UUID) error {
	err := transactSession(
		ctx,
		s.db,
		s.clock,
		"mark search session closing",
		sessionID,
		func(transaction fdb.Transaction) error {
			var current searchSessionRecord
			found, readErr := readSessionValue(transaction, searchSessionKey(sessionID), &current)
			if readErr != nil || !found || current.Closing {
				return readErr
			}

			clearSessionVersion(transaction, current)
			record := current
			record.Closing = true
			if writeErr := writeSessionValue(
				transaction,
				searchSessionKey(sessionID),
				record,
				maxSessionHeaderBytes,
			); writeErr != nil {
				return writeErr
			}

			slog.DebugContext(
				ctx,
				"search.session.close_commit_ready",
				slog.String("query_fingerprint", logFingerprint(sessionID)),
			)

			return nil
		},
	)
	if err != nil {
		return err
	}

	return nil
}

func (s *SearchSessionStore) cleanupSlice(
	ctx context.Context,
	sessionID uuid.UUID,
	limit int,
) (bool, error) {
	var done bool
	var err error
	if limit < 1 || limit > maxSessionCleanupKeys {
		return false, sessionFailure(
			ctx,
			"clean up search session",
			sessionID,
			fmt.Errorf("%w %d is outside 1 to %d", errLimit, limit, maxSessionCleanupKeys),
		)
	}

	removed := false
	err = transactSession(
		ctx,
		s.db,
		s.clock,
		"clean up search session",
		sessionID,
		func(transaction fdb.Transaction) error {
			done, removed = false, false

			var record searchSessionRecord
			found, readErr := readSessionValue(transaction, searchSessionKey(sessionID), &record)
			if readErr != nil {
				return readErr
			}

			if !found {
				done = true

				return nil
			}

			if !record.Closing {
				return errTheSessionIsNotClosing
			}

			children, rangeErr := readSliceChildren(transaction, record, limit)
			if rangeErr != nil {
				return rangeErr
			}

			cleared, clearErr := clearChildren(transaction, record, children, limit)
			if clearErr != nil {
				return clearErr
			}

			if cleared >= limit {
				return nil
			}

			transaction.Clear(fdb.Key(searchSessionExpiryKey(sessionID, record.IdleDeadline)))
			transaction.Clear(fdb.Key(searchSessionPresenceKey(record.Index, sessionID)))
			clearSessionVersion(transaction, record)
			transaction.Clear(fdb.Key(searchSessionKey(sessionID)))
			done, removed = true, true

			return nil
		},
	)
	if err != nil {
		return false, err
	}

	if removed {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.session.deleted",
			slog.String("query_fingerprint", logFingerprint(sessionID)),
		)
	}

	return done, nil
}
