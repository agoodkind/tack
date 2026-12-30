package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// SearchSessionStore persists query sessions in FoundationDB. It reads the
// current time from its clock to check and renew session deadlines.
type SearchSessionStore struct {
	db          fdb.Database
	clock       clock.Clock
	idleTimeout time.Duration
}

var _ searchdomain.SessionStore = (*SearchSessionStore)(nil)

// NewSearchSessionStore creates the FoundationDB session adapter.
//
// Each page commit reads the clock inside its transaction. It sets the idle
// deadline to idleTimeout after that time or to the absolute deadline,
// whichever is earlier.
//
//   - A session can replay an earlier page.
func NewSearchSessionStore(
	db fdb.Database,
	source clock.Clock,
	idleTimeout time.Duration,
) *SearchSessionStore {
	return &SearchSessionStore{db: db, clock: source, idleTimeout: idleTimeout}
}

// Load reads the session header and reassembles its query tokens.
//
// For a closing session, it returns the header without query tokens,
// because CleanupSlice deletes the token chunks before the header.
//
//   - A session can reassemble a query from multiple records.
func (s *SearchSessionStore) Load(
	ctx context.Context,
	sessionID uuid.UUID,
) (searchdomain.Session, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.load")(&operationErr)
	loaded, operationErr := s.load(ctx, sessionID)

	return loaded, operationErr
}

func (s *SearchSessionStore) load(
	ctx context.Context,
	sessionID uuid.UUID,
) (searchdomain.Session, error) {
	var err error
	var record searchSessionRecord
	var tokens []byte
	err = transactSession(
		ctx,
		s.db,
		s.clock,
		"load search session",
		sessionID,
		func(transaction fdb.Transaction) error {
			tokens = nil
			found, readErr := readSessionValue(transaction, searchSessionKey(sessionID), &record)
			if readErr != nil {
				return readErr
			}

			if !found {
				return searchdomain.ErrSessionNotFound
			}

			if record.Closing {
				return nil
			}

			keyRange, rangeErr := fdb.PrefixRange(
				searchSessionPartPrefix(sessionID, sessionTokenPart),
			)
			if rangeErr != nil {
				return sessionStepError{operation: "create token range", err: rangeErr}
			}

			chunks, rangeErr := transaction.GetRange(
				keyRange,
				fdb.RangeOptions{Limit: record.TokenChunks + 1},
			).GetSliceWithError()
			if rangeErr != nil {
				return sessionStepError{operation: "read query tokens", err: rangeErr}
			}

			var assembleErr error
			tokens, assembleErr = assembleSessionTokens(record, chunks)

			return assembleErr
		},
	)
	if err != nil {
		return searchdomain.Session{}, err
	}

	session, err := record.session(tokens)
	if err != nil {
		return searchdomain.Session{}, sessionFailure(ctx, "decode search session", sessionID, err)
	}

	return session, nil
}
