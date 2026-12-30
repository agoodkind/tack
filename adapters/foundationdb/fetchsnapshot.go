package foundationdb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// mutationSource represents the primary record of one node that a
// transaction read. Exists is false if the resolution record in the
// organization or the primary record does not exist.
type mutationSource struct {
	Exists   bool
	TypeKey  string
	Encoding []byte
	Node     node.Node
}

// ReadMutationSnapshot reads the node, its relationships, and the schema
// for orgID in one transaction.
//
// A caller can use the snapshot to prepare a mutation.
//
//   - A snapshot can include a node and its parent edge.
func (s *NodeStore) ReadMutationSnapshot(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (node.MutationSnapshot, node.SchemaSnapshot, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.read_mutation_snapshot")(&operationErr)
	snapshot, schema, operationErr := s.readMutationSnapshot(ctx, orgID, nodeID)

	return snapshot, schema, operationErr
}

// readNodeSnapshot reads the primary record and relationships of nodeID
// inside transaction.
func readNodeSnapshot(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (node.MutationSnapshot, error) {
	snapshot := node.MutationSnapshot{
		Exists:           false,
		Node:             absentNode(),
		Encoding:         nil,
		PrimaryDigest:    node.Digest{},
		ParentID:         uuid.Nil,
		Outgoing:         nil,
		OutgoingOverflow: false,
		Incoming:         nil,
		IncomingOverflow: false,
	}
	source, err := readMutationSource(ctx, transaction, orgID, nodeID)
	if err != nil || !source.Exists {
		return snapshot, err
	}

	outgoing, outgoingOverflow, err := readBoundedOutgoingSnapshots(ctx, transaction, orgID, nodeID)
	if err != nil {
		return snapshot, err
	}

	incoming, overflow, err := readIncomingSnapshots(ctx, transaction, orgID, nodeID)
	if err != nil {
		return snapshot, err
	}

	snapshot.Exists, snapshot.Node, snapshot.Encoding = true, source.Node, source.Encoding
	snapshot.PrimaryDigest = node.PrimaryDigest(source.Encoding)
	snapshot.ParentID = snapshotParent(outgoing)
	snapshot.Outgoing, snapshot.OutgoingOverflow = outgoing, outgoingOverflow
	snapshot.Incoming, snapshot.IncomingOverflow = incoming, overflow

	return snapshot, nil
}

// storedUUID decodes raw as a JSON string containing a UUID. storedUUID
// returns [uuid.Nil] when raw is absent, is not a JSON string, or does not
// contain a UUID.
func storedUUID(raw json.RawMessage) uuid.UUID {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return uuid.Nil
	}

	parsed, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil
	}

	return parsed
}

// absentNode returns a zero node when the snapshot lacks a primary record.
func absentNode() node.Node {
	return node.Node{
		ID:        uuid.Nil,
		OrgID:     uuid.Nil,
		NodeType:  "",
		Name:      "",
		Props:     nil,
		CreatedBy: uuid.Nil,
		UpdatedBy: uuid.Nil,
		CreatedAt: time.Time{},
		UpdatedAt: time.Time{},
	}
}

// readMutationSource reads the resolution record and primary record of
// nodeID inside transaction.
func readMutationSource(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (mutationSource, error) {
	absent := mutationSource{Exists: false, TypeKey: "", Encoding: nil, Node: absentNode()}
	resolved, err := transaction.Get(fdb.Key(nodeResolveKey(nodeID))).Get()
	if err != nil {
		return absent, searchReadFailure(ctx, "read node resolution "+nodeID.String(), err)
	}

	if len(resolved) == 0 {
		return absent, nil
	}

	var resolve node.Resolve
	if err := json.Unmarshal(resolved, &resolve); err != nil {
		return absent, nodeOperationFailure(ctx, "decode node resolution "+nodeID.String(), err)
	}

	if resolve.OrgID != orgID {
		return absent, nil
	}

	encoded, err := transaction.Get(fdb.Key(nodeInstanceKey(orgID, resolve.NodeType, nodeID))).Get()
	if err != nil {
		return absent, searchReadFailure(ctx, "read node "+nodeID.String(), err)
	}

	if len(encoded) == 0 {
		return absent, nil
	}

	var current node.Node
	if err := json.Unmarshal(encoded, &current); err != nil {
		return absent, nodeOperationFailure(ctx, "decode node "+nodeID.String(), err)
	}

	return mutationSource{
		Exists:   true,
		TypeKey:  resolve.NodeType,
		Encoding: encoded,
		Node:     current,
	}, nil
}

func (s *NodeStore) readMutationSnapshot(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (node.MutationSnapshot, node.SchemaSnapshot, error) {
	var snapshot node.MutationSnapshot
	var schema node.SchemaSnapshot
	err := runNodeReadTransaction(
		ctx,
		s.db,
		"read mutation snapshot of node "+nodeID.String(),
		func(transaction fdb.Transaction) error {
			var readErr error
			snapshot, readErr = readNodeSnapshot(ctx, transaction, orgID, nodeID)
			if readErr != nil {
				return readErr
			}

			schema, readErr = readSchemaSnapshot(ctx, transaction, orgID)

			return readErr
		},
	)

	return snapshot, schema, err
}
