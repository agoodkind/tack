package foundationdb

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

const (
	// maxSessionHeaderBytes bounds one encoded session header.
	maxSessionHeaderBytes = 64 << 10
	// sessionTokenChunkBytes bounds one stored chunk of query-token bytes.
	sessionTokenChunkBytes = 16 << 10
	// maxSessionVisitedIDs bounds the visited IDs one page commit writes.
	maxSessionVisitedIDs = 400
	// maxSessionResultIDs bounds the result IDs one replay record stores.
	maxSessionResultIDs = 25
	// maxSessionTokenChunks is the maximum number of stored query token chunks
	// for one session.
	maxSessionTokenChunks = 16
	// maxSessionTokenBytes is the maximum number of stored query token bytes
	// for one session.
	maxSessionTokenBytes = maxSessionTokenChunks * sessionTokenChunkBytes
)

// searchSessionRecord is the bounded session header. Query tokens are stored
// in separate chunk keys.
type searchSessionRecord struct {
	ID               uuid.UUID       `json:"id"`
	PrincipalID      uuid.UUID       `json:"principal_id"`
	AuthorityID      uuid.UUID       `json:"authority_id"`
	EntryPointID     uuid.UUID       `json:"entry_point_id"`
	Binding          string          `json:"binding"`
	Text             string          `json:"text"`
	Index            string          `json:"index"`
	NodeType         string          `json:"node_type"`
	AccessVersion    string          `json:"access_version"`
	AccessKeys       []string        `json:"access_keys"`
	Generation       int64           `json:"generation"`
	PITID            string          `json:"pit_id"`
	Sort             json.RawMessage `json:"sort,omitempty"`
	Version          uint64          `json:"version"`
	TokenBytes       int             `json:"token_bytes"`
	TokenChunks      int             `json:"token_chunks"`
	CreatedAt        time.Time       `json:"created_at"`
	IdleDeadline     time.Time       `json:"idle_deadline"`
	AbsoluteDeadline time.Time       `json:"absolute_deadline"`
	Complete         bool            `json:"complete"`
	Closing          bool            `json:"closing"`
}

// searchReplayRecord stores the result IDs and the completion flag that one
// session version committed.
type searchReplayRecord struct {
	ResultIDs []uuid.UUID `json:"result_ids"`
	Complete  bool        `json:"complete"`
}

func sessionRecordFor(session searchdomain.Session) searchSessionRecord {
	chunks := (len(
		session.Snapshot.QueryTokens,
	) + sessionTokenChunkBytes - 1) / sessionTokenChunkBytes

	return searchSessionRecord{
		ID:               session.ID,
		PrincipalID:      session.PrincipalID,
		AuthorityID:      session.AuthorityID,
		EntryPointID:     session.EntryPointID,
		Binding:          hex.EncodeToString(session.Binding[:]),
		Text:             session.Query.Text,
		Index:            session.Query.Index,
		NodeType:         session.Query.NodeType,
		AccessVersion:    session.Query.Access.Version,
		AccessKeys:       session.Query.Access.Keys,
		Generation:       session.Query.Generation,
		PITID:            session.Snapshot.PITID,
		Sort:             session.Sort,
		Version:          session.Version,
		TokenBytes:       len(session.Snapshot.QueryTokens),
		TokenChunks:      chunks,
		CreatedAt:        session.CreatedAt,
		IdleDeadline:     session.IdleDeadline,
		AbsoluteDeadline: session.AbsoluteDeadline,
		Complete:         session.Complete,
		Closing:          session.Closing,
	}
}

type sessionValue interface {
	searchSessionRecord | searchReplayRecord
}

func (r searchSessionRecord) session(tokens json.RawMessage) (searchdomain.Session, error) {
	var binding [32]byte
	decoded, err := hex.DecodeString(r.Binding)
	if err != nil || len(decoded) != len(binding) {
		wrapped := fmt.Errorf("session %s %w", r.ID, errBindingIsInvalid)
		slog.Error("foundationdb.session_failed", slog.Any("err", wrapped))

		return searchdomain.Session{}, wrapped
	}

	copy(binding[:], decoded)
	query := searchdomain.Query{
		Text:       r.Text,
		Index:      r.Index,
		NodeType:   r.NodeType,
		Access:     searchdomain.AccessFilter{Version: r.AccessVersion, Keys: r.AccessKeys},
		Generation: r.Generation,
	}

	return searchdomain.Session{
		ID:           r.ID,
		PrincipalID:  r.PrincipalID,
		AuthorityID:  r.AuthorityID,
		EntryPointID: r.EntryPointID,
		Binding:      binding,
		Query:        query,
		Snapshot: searchdomain.Snapshot{
			PITID:       r.PITID,
			Index:       r.Index,
			QueryTokens: tokens,
		},
		Sort:             r.Sort,
		Version:          r.Version,
		CreatedAt:        r.CreatedAt,
		IdleDeadline:     r.IdleDeadline,
		AbsoluteDeadline: r.AbsoluteDeadline,
		Complete:         r.Complete,
		Closing:          r.Closing,
	}, nil
}
