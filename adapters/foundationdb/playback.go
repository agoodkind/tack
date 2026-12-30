package foundationdb

import (
	"context"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// maxSessionPositionBytes bounds the stored sort position and point-in-time
// ID.
const maxSessionPositionBytes = 8 << 10

// Replay returns the result IDs and completion state that the page at
// version committed.
//
// It neither advances nor renews the session.
//
//   - A replay can return two result IDs and a completion flag.
func (s *SearchSessionStore) Replay(
	ctx context.Context,
	sessionID uuid.UUID,
	version uint64,
) (searchdomain.PageCommit, bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.replay")(&operationErr)
	commit, found, operationErr := s.replay(ctx, sessionID, version)

	return commit, found, operationErr
}

// HasVisited reports which node IDs the session already consumed, in one
// bounded read transaction.
//
// The caller can omit those nodes from later results.
//
//   - A page can contain one visited ID and one new ID.
func (s *SearchSessionStore) HasVisited(
	ctx context.Context,
	sessionID uuid.UUID,
	nodeIDs []uuid.UUID,
) (map[uuid.UUID]bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_session.visited")(&operationErr)
	visited, operationErr := s.hasVisited(ctx, sessionID, nodeIDs)

	return visited, operationErr
}

func (s *SearchSessionStore) replay(
	ctx context.Context,
	sessionID uuid.UUID,
	version uint64,
) (searchdomain.PageCommit, bool, error) {
	var found bool
	var err error
	var record searchReplayRecord
	err = transactSession(
		ctx,
		s.db,
		s.clock,
		"read search replay",
		sessionID,
		func(tr fdb.Transaction) error {
			var readErr error
			found, readErr = readSessionValue(
				tr,
				searchSessionReplayKey(sessionID, version),
				&record,
			)

			return readErr
		},
	)
	if err != nil || !found {
		return searchdomain.PageCommit{}, false, err
	}

	return searchdomain.PageCommit{
		Sort:      nil,
		PITID:     "",
		Visited:   nil,
		ResultIDs: record.ResultIDs,
		Complete:  record.Complete,
	}, true, nil
}

func (s *SearchSessionStore) hasVisited(
	ctx context.Context,
	sessionID uuid.UUID,
	nodeIDs []uuid.UUID,
) (map[uuid.UUID]bool, error) {
	var visited map[uuid.UUID]bool
	var err error
	if len(nodeIDs) > maxSessionVisitedIDs {
		return nil, sessionFailure(
			ctx,
			"read visited nodes",
			sessionID,
			fmt.Errorf(
				"%d node IDs exceed the %d%w",
				len(nodeIDs),
				maxSessionVisitedIDs,
				errIDBound,
			),
		)
	}

	visited = make(map[uuid.UUID]bool, len(nodeIDs))
	err = transactSession(
		ctx,
		s.db,
		s.clock,
		"read visited nodes",
		sessionID,
		func(tr fdb.Transaction) error {
			futures := make([]fdb.FutureByteSlice, len(nodeIDs))
			for position, nodeID := range nodeIDs {
				futures[position] = tr.Get(fdb.Key(searchSessionVisitedKey(sessionID, nodeID)))
			}

			for position, future := range futures {
				value, readErr := future.Get()
				if readErr != nil {
					return sessionStepError{
						operation: "read visited node " + nodeIDs[position].String(),
						err:       readErr,
					}
				}

				visited[nodeIDs[position]] = len(value) > 0
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return visited, nil
}
