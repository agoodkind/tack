package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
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

// NewNodeTypeStore creates the node type store. It requests no search
// rescan until [Stores.EnableSearchWork] runs.
func NewNodeTypeStore(db fdb.Database, source clock.Clock) *NodeTypeStore {
	return &NodeTypeStore{db: db, clock: source, searchWork: false}
}

// Set stores nt and its type-key index entry. It increments the
// organization's metadata epoch when the stored record changes. When search
// work is enabled and the type key, features, or hierarchy declaration
// changed, Set also requests an access rescan. If the stored record changes, the
// transaction also writes its change event.
func (s *NodeTypeStore) Set(ctx context.Context, nt *node.Type) (err error) {
	defer telemetry.FDBOp(ctx, "store.node_type.set")(&err)
	b, err := json.Marshal(nt)
	if err != nil {
		return nodeOperationFailure(ctx, "marshal node type "+nt.ID.String(), err)
	}

	changes, err := beginMutationAudit(ctx, nt.OrgID)
	if err != nil {
		return err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"set node type "+nt.ID.String(),
		func(tr fdb.Transaction) error {
			changes.startAttempt()
			key := nodeTypeDefKey(nt.OrgID, nt.ID)
			previous, readErr := tr.Get(fdb.Key(key)).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read node type "+nt.ID.String(), readErr)
			}

			if err := updateNodeTypeIndex(
				ctx,
				tr,
				s.clock.Now(),
				s.searchWork,
				nt.OrgID,
				nt.ID,
				previous,
				nt,
			); err != nil {
				return err
			}

			tr.Set(fdb.Key(key), b)

			return recordMetadataChange(
				ctx,
				tr,
				changes,
				nodeTypeTarget(nt.ID, nt.TypeKey),
				previous,
				b,
			)
		},
	)
	if err != nil {
		return err
	}

	changes.finish(ctx)

	return nil
}

func (s *NodeTypeStore) Get(
	ctx context.Context,
	orgID uuid.UUID,
	typeID uuid.UUID,
) (*node.Type, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.get")(&operationErr)
	out, operationErr := getMetadata[node.Type](
		ctx,
		s.db,
		nodeTypeDefKey(orgID, typeID),
		"node type "+typeID.String(),
	)

	return out, operationErr
}

func (s *NodeTypeStore) List(
	ctx context.Context,
	orgID uuid.UUID,
) ([]*node.Type, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.list")(&operationErr)
	types, operationErr := listMetadata[node.Type](ctx, s.db, nodeTypeDefPrefix(orgID), "node type")

	return types, operationErr
}

// Delete removes one node type record and its type-key index entry. If the record exists,
// the same transaction writes a change event for the deletion.
func (s *NodeTypeStore) Delete(ctx context.Context, orgID, typeID uuid.UUID) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.delete")(&operationErr)
	operationErr = s.delete(ctx, orgID, typeID)

	return operationErr
}

func (s *NodeTypeStore) delete(ctx context.Context, orgID, typeID uuid.UUID) error {
	return deleteMetadata(
		ctx,
		s.db,
		orgID,
		typeID,
		"node type",
		nodeTypeDefKey(orgID, typeID),
		func(transaction fdb.Transaction, previous []byte) error {
			return updateNodeTypeIndex(
				ctx,
				transaction,
				s.clock.Now(),
				s.searchWork,
				orgID,
				typeID,
				previous,
				nil,
			)
		},
		storedNodeTypeTarget,
	)
}
