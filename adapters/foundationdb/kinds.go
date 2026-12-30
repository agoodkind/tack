package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// NodeTypeStore implements node.TypeRepository using FoundationDB. When
// searchWork is true, a node type write requests a search rescan stamped by
// the clock.
type NodeTypeStore struct {
	db         fdb.Database
	clock      clock.Clock
	searchWork bool
}

// NewNodeTypeStore creates the node type store.
//
// It requests no search rescan until [Stores.EnableSearchWork] runs.
//
//   - A type can exist before search scheduling starts.
func NewNodeTypeStore(db fdb.Database, source clock.Clock) *NodeTypeStore {
	return &NodeTypeStore{db: db, clock: source, searchWork: false}
}

// Set stores nt and its type-key index entry.
//
// It increments the organization's metadata epoch when the stored record
// changes. When search work is enabled and the type key, features, or
// hierarchy declaration changed, Set also requests an access rescan. If the
// stored record changes, the transaction also writes its change event.
//
//   - The key "task" can identify a stored type.
func (s *NodeTypeStore) Set(ctx context.Context, nt *node.Type) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.set")(&operationErr)
	operationErr = s.set(ctx, nt)

	return operationErr
}

func (s *NodeTypeStore) set(ctx context.Context, nodeType *node.Type) error {
	encoded, err := json.Marshal(nodeType)
	if err != nil {
		return nodeOperationFailure(ctx, "marshal node type "+nodeType.ID.String(), err)
	}

	changes, err := beginMutationAudit(ctx, nodeType.OrgID)
	if err != nil {
		return err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"set node type "+nodeType.ID.String(),
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			key := nodeTypeDefKey(nodeType.OrgID, nodeType.ID)
			previous, readErr := transaction.Get(fdb.Key(key)).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read node type "+nodeType.ID.String(), readErr)
			}

			if err := updateNodeTypeIndex(
				ctx,
				transaction,
				s.clock.Now(),
				s.searchWork,
				nodeType.OrgID,
				nodeType.ID,
				previous,
				nodeType,
			); err != nil {
				return err
			}

			transaction.Set(fdb.Key(key), encoded)

			return recordMetadataChange(
				ctx,
				transaction,
				changes,
				nodeTypeTarget(nodeType.ID, nodeType.TypeKey),
				previous,
				encoded,
			)
		},
	)
	if err != nil {
		return err
	}

	changes.finish(ctx)

	return nil
}
