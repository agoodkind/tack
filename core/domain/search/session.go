package search

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrSessionChanged means another call committed the cursor's session
	// version first. The caller replays the committed page instead.
	ErrSessionChanged = errors.New("search session changed")
	// ErrSessionExpired means the idle or absolute deadline passed.
	ErrSessionExpired = errors.New("search session expired")
	// ErrSessionNotFound means no session exists for the cursor.
	ErrSessionNotFound = errors.New("search session was not found")
	// ErrSessionMismatch means the request no longer matches the session
	// binding.
	ErrSessionMismatch = errors.New("search request does not match its session")
	// ErrSessionStepNotStarted matches a cleanup step that made no transaction
	// attempt because its request context had ended.
	ErrSessionStepNotStarted = errors.New("search session step did not start")
)

// Session is the durable continuation state of one search. FoundationDB
// stores it, and every Tack process reads it. Version counts committed
// responses.
type Session struct {
	ID, PrincipalID, AuthorityID, EntryPointID uuid.UUID
	Binding                                    [sha256.Size]byte
	Query                                      Query
	Snapshot                                   Snapshot
	// Sort is the exact raw sort array of the last consumed page match.
	Sort                                      json.RawMessage
	Version                                   uint64
	CreatedAt, IdleDeadline, AbsoluteDeadline time.Time
	Complete, Closing                         bool
}

// Expired reports whether either deadline passed at now.
//
// The idle deadline expires the session even at exact equality.
//
//	true
func (s Session) Expired(now time.Time) bool {
	return !now.Before(s.IdleDeadline) || !now.Before(s.AbsoluteDeadline)
}

// Continuable reports whether the session can serve another page at now.
//
// A closing session and an expired session serve no page. The session
// binding includes the restore epoch. A session opened under an earlier
// restore epoch fails every continuation with ErrSessionMismatch.
//
//	false
func (s Session) Continuable(now time.Time, restoreEpoch int64) bool {
	return !s.Closing && s.Query.Generation == restoreEpoch && !s.Expired(now)
}

// PageCommit is the exact consumed position and bounded response of one
// public page. The replay record stores ResultIDs and Complete.
type PageCommit struct {
	Sort      json.RawMessage
	PITID     string
	Visited   []uuid.UUID
	ResultIDs []uuid.UUID
	Complete  bool
}

// CleanupStep identifies the failed session cleanup step and supplies the
// default audit failure code. The session store uses another code when a
// step makes no transaction attempt or a commit has an uncertain result.
type CleanupStep string

const (
	// CleanupClose is the step that marks a session closing.
	CleanupClose CleanupStep = "session_close_failed"
	// CleanupDelete is the step that loads a session for deletion or deletes
	// its records.
	CleanupDelete CleanupStep = "session_delete_failed"
)

// SessionStore persists sessions, visited nodes, and replay records.
type SessionStore interface {
	Create(ctx context.Context, session Session) (Session, error)
	Load(ctx context.Context, sessionID uuid.UUID) (Session, error)
	Replay(ctx context.Context, sessionID uuid.UUID, version uint64) (PageCommit, bool, error)
	HasVisited(
		ctx context.Context,
		sessionID uuid.UUID,
		nodeIDs []uuid.UUID,
	) (map[uuid.UUID]bool, error)
	CommitPage(
		ctx context.Context,
		sessionID uuid.UUID,
		version uint64,
		page PageCommit,
	) (Session, error)
	BeginCleanup(ctx context.Context, sessionID uuid.UUID) error
	CleanupSlice(ctx context.Context, sessionID uuid.UUID, limit int) (bool, error)
}

// RankingVersion identifies the scoring formula that encodeRankRequest uses
// for ranked page requests. Its current value is "2". SessionBinding hashes
// it with the other session identity parts. Sessions from a release with
// another RankingVersion fail every continuation and every replay with
// ErrSessionMismatch. A scoring change requires a new RankingVersion.
const RankingVersion = "2"

// SessionBinding returns RankedSessionBinding for RankingVersion.
//
// The current ranking version contributes to the digest.
//
//	RankingVersion: "2"
func SessionBinding(
	principalID uuid.UUID,
	authorityID uuid.UUID,
	entryPointID uuid.UUID,
	query Query,
) [sha256.Size]byte {
	return RankedSessionBinding(RankingVersion, principalID, authorityID, entryPointID, query)
}

// RankedSessionBinding hashes the ranking version, restore epoch,
// principal, permission authority, entry point, query text, node type,
// physical index, access version, and access keys using length-prefixed
// serialization.
//
// Changing the ranking version changes the input to the digest.
//
//	Effect: The prior binding no longer matches.
func RankedSessionBinding(
	rankingVersion string,
	principalID uuid.UUID,
	authorityID uuid.UUID,
	entryPointID uuid.UUID,
	query Query,
) [sha256.Size]byte {
	var identity bytes.Buffer
	writeIdentityPart(&identity, []byte(rankingVersion))
	writeIdentityPart(&identity, []byte(strconv.FormatInt(query.Generation, 10)))
	writeIdentityPart(&identity, principalID[:])
	writeIdentityPart(&identity, authorityID[:])
	writeIdentityPart(&identity, entryPointID[:])
	writeIdentityPart(&identity, []byte(query.Text))
	writeIdentityPart(&identity, []byte(query.NodeType))
	writeIdentityPart(&identity, []byte(query.Index))
	writeIdentityPart(&identity, []byte(query.Access.Version))

	for _, key := range query.Access.Keys {
		writeIdentityPart(&identity, []byte(key))
	}

	return sha256.Sum256(identity.Bytes())
}
