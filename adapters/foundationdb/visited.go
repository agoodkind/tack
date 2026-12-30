package foundationdb

import (
	"context"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CommitPage atomically stores page progress, visited IDs, and replay
// results.
//
// A concurrent commit for this version returns
// searchdomain.ErrSessionChanged.
//
//   - A later retry can replay the saved result IDs.
func (s *SearchSessionStore) CommitPage(
	ctx context.Context,
	sessionID uuid.UUID,
	version uint64,
	commit searchdomain.PageCommit,
) (searchdomain.Session, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.commit")(&operationErr)
	committed, operationErr := s.commitPage(ctx, sessionID, version, commit)

	return committed, operationErr
}

func (s *SearchSessionStore) commitPage(
	ctx context.Context,
	sessionID uuid.UUID,
	version uint64,
	commit searchdomain.PageCommit,
) (searchdomain.Session, error) {
	var err error
	if len(commit.Visited) > maxSessionVisitedIDs || len(commit.ResultIDs) > maxSessionResultIDs ||
		len(commit.Sort)+len(commit.PITID) > maxSessionPositionBytes || commit.PITID == "" {
		return searchdomain.Session{}, sessionFailure(
			ctx,
			"commit search page",
			sessionID,
			errThePageExceedsItsVisitedResultOrPositionBounds,
		)
	}

	var record searchSessionRecord
	err = transactSession(
		ctx,
		s.db,
		s.clock,
		"commit search page",
		sessionID,
		func(transaction fdb.Transaction) error {
			// Each attempt decodes into a new record. The sort value of an earlier
			// attempt must not replace an absent stored sort value.
			var stored searchSessionRecord
			found, readErr := readSessionValue(transaction, searchSessionKey(sessionID), &stored)
			switch {
			case readErr != nil:
				return readErr
			case !found:
				return searchdomain.ErrSessionNotFound
			case stored.Version != version:
				return searchdomain.ErrSessionChanged
			case stored.Closing || !s.clock.Now().Before(
				stored.IdleDeadline,
			) || !s.clock.Now().Before(stored.AbsoluteDeadline):
				return searchdomain.ErrSessionExpired
			}

			var applyErr error
			record, applyErr = s.applyPageCommit(transaction, stored, version, commit)
			if applyErr != nil {
				return applyErr
			}

			slog.DebugContext(
				ctx,
				"search.session.page_commit_ready",
				slog.String("query_fingerprint", logFingerprint(sessionID)),
			)

			return nil
		},
	)
	if err != nil {
		return searchdomain.Session{}, err
	}

	telemetry.L(ctx).DebugContext(
		ctx,
		"search.session.page_committed",
		slog.String("query_fingerprint", logFingerprint(sessionID)),
		slog.Uint64("version", record.Version),
		slog.Int("results", len(commit.ResultIDs)),
		slog.Bool("complete", commit.Complete),
	)

	return record.session(nil)
}

// applyPageCommit writes one page commit in tr and returns the new header.
// The caller filters commit.Visited at this session
// version. Each visited record in commit.Visited is new.
func (s *SearchSessionStore) applyPageCommit(
	transaction fdb.Transaction,
	stored searchSessionRecord,
	version uint64,
	commit searchdomain.PageCommit,
) (searchSessionRecord, error) {
	sessionID := stored.ID

	for _, nodeID := range commit.Visited {
		transaction.Set(fdb.Key(searchSessionVisitedKey(sessionID, nodeID)), []byte{1})
	}

	replay := searchReplayRecord{ResultIDs: commit.ResultIDs, Complete: commit.Complete}
	if err := writeSessionValue(
		transaction,
		searchSessionReplayKey(sessionID, version),
		replay,
		maxSessionHeaderBytes,
	); err != nil {
		return stored, err
	}

	if version > 0 {
		transaction.Clear(fdb.Key(searchSessionReplayKey(sessionID, version-1)))
	}

	record := stored
	transaction.Clear(fdb.Key(searchSessionExpiryKey(sessionID, record.IdleDeadline)))
	record.IdleDeadline = s.clock.Now().Add(s.idleTimeout)
	if record.IdleDeadline.After(record.AbsoluteDeadline) {
		record.IdleDeadline = record.AbsoluteDeadline
	}

	transaction.Set(fdb.Key(searchSessionExpiryKey(sessionID, record.IdleDeadline)), nil)
	if commit.Complete {
		clearSessionVersion(transaction, record)
	}

	record.Sort, record.PITID, record.Complete, record.Version = commit.Sort, commit.PITID, commit.Complete, version+1
	if err := writeSessionValue(
		transaction,
		searchSessionKey(sessionID),
		record,
		maxSessionHeaderBytes,
	); err != nil {
		return stored, err
	}

	return record, nil
}
