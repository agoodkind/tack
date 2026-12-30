package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Get reads one node type by organization and type ID.
//
// The store decodes the type from its primary record.
//
//   - A missing type returns nil.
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

// List reads the node types in one organization.
//
// The scan uses the organization prefix of the type records.
//
//   - An organization without types returns an empty slice.
func (s *NodeTypeStore) List(
	ctx context.Context,
	orgID uuid.UUID,
) ([]*node.Type, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.list")(&operationErr)
	types, operationErr := listMetadata[node.Type](ctx, s.db, nodeTypeDefPrefix(orgID), "node type")

	return types, operationErr
}

// Delete removes one node type record and its type-key index entry.
//
// If the record exists, the same transaction writes a change event for the
// deletion.
//
//   - Deleting a type removes its key from the index.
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
