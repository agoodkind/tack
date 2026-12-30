package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
	"goodkind.io/tack/core/telemetry"
)

// SearchSessions constructs the query session store on the shared
// connection.
//
// The store saves progress and replay results together.
//
//   - A store can load a saved query.
func (s *Stores) SearchSessions(source clock.Clock, idleTimeout time.Duration) *SearchSessionStore {
	return NewSearchSessionStore(s.db, source, idleTimeout)
}

// SearchRollouts constructs the access policy rollout store on the shared
// connection with the injected clock.
//
// The store tracks policy versions for each authority.
//
//   - A store can read the active policy version.
func (s *Stores) SearchRollouts(
	source clock.Clock,
	policies *searchaccess.PolicySet,
) *SearchAccessRolloutStore {
	return NewSearchAccessRolloutStore(s.db, NewSearchWorkStore(s.db, source), policies)
}

// SearchRebuilds constructs the index replacement store on the shared
// connection with the injected clock.
//
// Its session store deletes expired sessions and renews no idle deadline.
//
//   - A store can read the current replacement.
func (s *Stores) SearchRebuilds(source clock.Clock) *SearchRebuildStore {
	return NewSearchRebuildStore(
		s.db,
		NewSearchWorkStore(s.db, source),
		NewSearchSessionStore(s.db, source, 0),
	)
}

// SearchRestoreEpoch reads the restore epoch that a restored index
// replacement increments.
//
// Every session binds it.
//
//   - A restore can advance the epoch from 1 to 2.
func (s *Stores) SearchRestoreEpoch(ctx context.Context) (int64, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_restore_epoch.read")(&operationErr)
	epoch, operationErr := s.searchRestoreEpoch(ctx)

	return epoch, operationErr
}

// NodeSummaries constructs the bounded summary reader on the shared
// connection.
//
// The reader preserves the order of the requested IDs.
//
//   - The reader can fetch two summaries together.
func (s *Stores) NodeSummaries(policies *searchaccess.PolicySet) *NodeSummaryStore {
	return NewNodeSummaryStore(s.db, policies)
}

// ServingSearchIndex reads the serving physical index that ops search
// provision recorded.
//
// It returns [searchdomain.ErrNoServingIndex] when none is recorded.
//
//   - A provisioned index can have the name "nodes-2".
func (s *Stores) ServingSearchIndex(ctx context.Context) (string, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_index.read")(&operationErr)
	index, operationErr := s.servingSearchIndex(ctx)

	return index, operationErr
}

func (s *Stores) searchRestoreEpoch(ctx context.Context) (int64, error) {
	var err error
	var encoded []byte
	err = transactSession(
		ctx,
		s.db,
		s.Nodes.clock,
		"read search restore epoch",
		uuid.Nil,
		func(tr fdb.Transaction) error {
			value, readErr := tr.Get(fdb.Key(searchRestoreEpochKey())).Get()
			if readErr != nil {
				return sessionStepError{operation: "read search restore epoch", err: readErr}
			}

			encoded = value

			return nil
		},
	)
	if err != nil || len(encoded) == 0 {
		return 0, err
	}

	return unpackCounter(ctx, encoded)
}

func (s *Stores) servingSearchIndex(ctx context.Context) (string, error) {
	var index string
	err := transactSession(
		ctx,
		s.db,
		s.Nodes.clock,
		"read serving search index",
		uuid.Nil,
		func(tr fdb.Transaction) error {
			value, readErr := tr.Get(fdb.Key(searchIndexKey())).Get()
			if readErr != nil {
				return sessionStepError{operation: "read serving search index", err: readErr}
			}

			index = string(value)

			return nil
		},
	)
	if err != nil {
		return "", err
	}

	if index == "" {
		return "", searchdomain.ErrNoServingIndex
	}

	return index, nil
}
