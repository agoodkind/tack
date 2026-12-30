package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// ExpiredSessions returns at most limit session IDs with expiry keys in
// minute buckets earlier than the current minute.
//
// It starts with the oldest minute bucket. Within a minute it orders
// results by bucket and session ID rather than age.
//
//   - One minute bucket can contain two expired sessions.
func (s *SearchSessionStore) ExpiredSessions(
	ctx context.Context,
	limit int,
) ([]uuid.UUID, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.expired")(&operationErr)
	sessionIDs, operationErr := s.expiredSessions(ctx, limit)

	return sessionIDs, operationErr
}

func (s *SearchSessionStore) expiredSessions(
	ctx context.Context,
	limit int,
) ([]uuid.UUID, error) {
	var sessionIDs []uuid.UUID
	var err error
	begin, end := searchSessionExpiryRange(s.clock.Now())
	err = transactSession(
		ctx,
		s.db,
		s.clock,
		"list expired search sessions",
		uuid.Nil,
		func(tr fdb.Transaction) error {
			sessionIDs = sessionIDs[:0]
			keys, readErr := tr.GetRange(
				fdb.KeyRange{Begin: fdb.Key(begin), End: fdb.Key(end)},
				fdb.RangeOptions{Limit: limit},
			).GetSliceWithError()
			if readErr != nil {
				return sessionStepError{operation: "read expiry keys", err: readErr}
			}

			for _, key := range keys {
				unpacked, unpackErr := tuple.Unpack(stripPrefix(key.Key))
				if unpackErr != nil || len(unpacked) <= expirySessionIDPosition {
					wrapped := fmt.Errorf("%w %x", errDecodeExpiryKey, key.Key)
					slog.ErrorContext(
						ctx,
						"foundationdb.expired_sessions_failed",
						slog.Any("err", wrapped),
					)

					return wrapped
				}

				text, _ := unpacked[expirySessionIDPosition].(string)
				sessionID, parseErr := uuid.Parse(text)
				if parseErr != nil {
					return sessionStepError{
						operation: "decode expired session ID " + text,
						err:       parseErr,
					}
				}

				sessionIDs = append(sessionIDs, sessionID)
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return sessionIDs, nil
}
