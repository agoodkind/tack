package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// RetireIndexSessions deletes expired sessions before index removal.
//
// The cleanup targets sessions for the retiring index.
//
//   - A session past expiry can leave the retiring index.
func (s *SearchRebuildStore) RetireIndexSessions(
	ctx context.Context,
	index string,
	limit int,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.retire_sessions")(&operationErr)
	remaining, operationErr := s.retireIndexSessions(ctx, index, limit)

	return remaining, operationErr
}

func (s *SearchRebuildStore) retireIndexSessions(
	ctx context.Context,
	index string,
	limit int,
) (bool, error) {
	var remaining bool
	var err error
	var sessionIDs []uuid.UUID
	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			keyRange, rangeErr := fdb.PrefixRange(searchSessionPresencePrefix(index))
			if rangeErr != nil {
				return searchReadFailure(ctx, "create session presence range", rangeErr)
			}

			items, readErr := transaction.GetRange(
				keyRange,
				fdb.RangeOptions{Limit: limit},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read session presence", readErr)
			}

			sessionIDs = make([]uuid.UUID, 0, len(items))
			for _, item := range items {
				sessionID, decodeErr := lastTupleID(ctx, item.Key)
				if decodeErr != nil {
					return decodeErr
				}

				sessionIDs = append(sessionIDs, sessionID)
			}

			return nil
		},
	)
	if err != nil {
		return false, searchStorageError(
			ctx,
			"search.rebuild.sessions_failed",
			"read sessions of index "+index,
			uuid.Nil,
			err,
		)
	}

	now := s.work.clock.Now()

	remaining = len(sessionIDs) == limit
	for _, sessionID := range sessionIDs {
		kept, retireErr := s.retireSession(ctx, index, sessionID, now)
		if retireErr != nil {
			return true, retireErr
		}

		remaining = remaining || kept
	}

	return remaining, nil
}

// retireSession deletes one bounded slice of a session that cannot serve
// another page. It directly removes a presence entry without a session
// header. It reports whether the session still exists afterward.
func (s *SearchRebuildStore) retireSession(
	ctx context.Context,
	index string,
	sessionID uuid.UUID,
	now time.Time,
) (bool, error) {
	var record searchSessionRecord
	var found bool
	var restoreEpoch int64
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			var readErr error
			found, readErr = readSessionValue(transaction, searchSessionKey(sessionID), &record)
			if readErr != nil {
				return readErr
			}

			if !found {
				transaction.Clear(fdb.Key(searchSessionPresenceKey(index, sessionID)))

				return nil
			}

			restoreEpoch, readErr = readSearchCounter(ctx, transaction, searchRestoreEpochKey())

			return readErr
		},
	)
	if err != nil {
		failure := searchStorageError(
			ctx,
			"search.rebuild.session_read_failed",
			"read session "+sessionID.String(),
			uuid.Nil,
			err,
		)

		return true, failure
	}

	if !found {
		return false, nil
	}

	session, err := record.session(nil)
	if err != nil {
		failure := searchStorageError(
			ctx,
			"search.rebuild.session_read_failed",
			"decode session "+sessionID.String(),
			uuid.Nil,
			err,
		)

		return true, failure
	}

	if session.Continuable(now, restoreEpoch) {
		return true, nil
	}

	if !record.Closing {
		if err := s.sessions.BeginCleanup(ctx, sessionID); err != nil {
			return true, err
		}
	}

	deleted, err := s.sessions.CleanupSlice(ctx, sessionID, maxSessionCleanupKeys)

	return !deleted, err
}
