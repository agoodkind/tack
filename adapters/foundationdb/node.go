package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// NodeStore implements node.Repository using FoundationDB. When
// searchWork is true, each node write schedules search work in the same
// transaction and stamps it with a time from s.clock. When writeFence is
// set, each node write transaction attempt calls it for the written node.
type NodeStore struct {
	db         fdb.Database
	clock      clock.Clock
	searchWork bool
	writeFence mutationFence
	// sequenceLocks lets the store write each sequence counter in one
	// transaction at a time.
	sequenceLocks *sequenceLockSet
}

// NewNodeStore creates the node store.
//
// It schedules no search work until [Stores.EnableSearchWork] runs.
//
//   - A new store can save a node without scheduling search work.
func NewNodeStore(db fdb.Database, source clock.Clock) *NodeStore {
	return &NodeStore{
		db:            db,
		clock:         source,
		searchWork:    false,
		writeFence:    fenceNodeMutation,
		sequenceLocks: newSequenceLockSet(),
	}
}

// Get resolves the node by ID through its global resolution record.
//
// The caller must supply the organization that owns the node.
//
//   - A node in another organization returns nil.
func (s *NodeStore) Get(ctx context.Context, orgID, nodeID uuid.UUID) (*node.Node, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.get")(&operationErr)
	n, operationErr := s.get(ctx, orgID, nodeID)

	return n, operationErr
}

// Set stores a node and its view.
//
// When search work is enabled, the same transaction also schedules search
// work for the node.
//
//   - A name change updates both the primary record and its view.
func (s *NodeStore) Set(ctx context.Context, current *node.Node, view *node.View) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.set")(&operationErr)
	operationErr = s.set(ctx, current, view)

	return operationErr
}

func (s *NodeStore) get(ctx context.Context, orgID, nodeID uuid.UUID) (*node.Node, error) {
	var err error
	var encoded []byte
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"node.get",
		func(transaction fdb.Transaction) error {
			resolve, readErr := readResolution(ctx, transaction, nodeID)
			if readErr != nil {
				return readErr
			}

			if resolve == nil || resolve.OrgID != orgID {
				encoded = nil

				return nil
			}

			encoded, readErr = transaction.Get(
				fdb.Key(nodeInstanceKey(orgID, resolve.NodeType, nodeID)),
			).Get()
			if readErr != nil {
				return nodeOperationFailure(ctx, "read node "+nodeID.String(), readErr)
			}

			return nil
		},
	)
	if err != nil {
		if searchFailureWasLogged(err) {
			return nil, err
		}

		wrapped := fmt.Errorf("fdb get node %s: %w", nodeID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.get_failed",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", nodeID.String()),
		)

		return nil, wrapped
	}

	if len(encoded) == 0 {
		return nil, nil
	}

	var current node.Node
	if err := json.Unmarshal(encoded, &current); err != nil {
		wrapped := fmt.Errorf("unmarshal node %s: %w", nodeID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.decode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", nodeID.String()),
		)

		return nil, wrapped
	}

	return &current, nil
}
