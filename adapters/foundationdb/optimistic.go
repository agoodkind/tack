package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// GetForUpdate reads the primary record for nodeID in orgID in one read
// transaction.
//
// GetForUpdate returns the decoded node and the SHA-256 digest of the
// stored bytes. If the node does not exist in orgID, GetForUpdate returns a
// nil node, a zero digest, and a nil error.
//
//   - A later write can compare the returned digest.
func (s *NodeStore) GetForUpdate(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (*node.Node, node.Digest, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.get_for_update")(&operationErr)
	current, digest, operationErr := s.getForUpdate(ctx, orgID, nodeID)

	return current, digest, operationErr
}

// UpdateAtomicFrom writes like UpdateAtomic without changing relationships.
//
// UpdateAtomicFrom compares the stored record digest with readDigest from
// GetForUpdate inside the write transaction. If the digests differ,
// UpdateAtomicFrom logs node.mutation_refused, returns an error that wraps
// domain.ErrConflict, and does not change the node record, view, indexes,
// or relationships.
//
//   - A stale digest prevents the write.
func (s *NodeStore) UpdateAtomicFrom(
	ctx context.Context,
	readDigest node.Digest,
	current *node.Node,
	view *node.View,
	oldProps map[string]json.RawMessage,
	indexedProps []string,
	referenceKeys []node.ReferenceKey,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.update_atomic_from")(&operationErr)
	operationErr = s.updateAtomicFrom(
		ctx,
		readDigest,
		current,
		view,
		oldProps,
		indexedProps,
		referenceKeys,
	)

	return operationErr
}

func (s *NodeStore) getForUpdate(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (*node.Node, node.Digest, error) {
	var err error
	var source mutationSource
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"read node "+nodeID.String()+" for an update",
		func(tr fdb.Transaction) error {
			var readErr error
			source, readErr = readMutationSource(ctx, tr, orgID, nodeID)

			return readErr
		},
	)
	if err != nil || !source.Exists {
		return nil, node.Digest{}, err
	}

	return &source.Node, node.PrimaryDigest(source.Encoding), nil
}

func (s *NodeStore) updateAtomicFrom(
	ctx context.Context,
	readDigest node.Digest,
	current *node.Node,
	view *node.View,
	oldProps map[string]json.RawMessage,
	indexedProps []string,
	referenceKeys []node.ReferenceKey,
) error {
	return s.updateAtomic(
		ctx,
		&readDigest,
		current,
		view,
		oldProps,
		indexedProps,
		referenceKeys,
		nil,
	)
}
