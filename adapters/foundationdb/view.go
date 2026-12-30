package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// ViewStore implements node.Reader using the node_view materialized records.
// All reads go through node_view keys; the service layer does not read the
// primary node_instance records directly.
type ViewStore struct {
	db fdb.Database
}

// NewViewStore reads materialized node views from db.
//
// The reader uses global resolution records to locate each view.
//
//   - A read can resolve a view from a single node ID.
func NewViewStore(db fdb.Database) *ViewStore {
	return &ViewStore{db: db}
}

// Get resolves the node by ID via the global resolve record, then fetches
// its materialized view.
//
// The caller only needs the node ID.
//
//   - A missing resolution record returns nil.
func (s *ViewStore) Get(ctx context.Context, nodeID uuid.UUID) (*node.View, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.view.get")(&operationErr)
	view, operationErr := s.get(ctx, nodeID)

	return view, operationErr
}

func readResolution(
	ctx context.Context,
	transaction fdb.Transaction,
	nodeID uuid.UUID,
) (*node.Resolve, error) {
	encoded, err := transaction.Get(fdb.Key(nodeResolveKey(nodeID))).Get()
	if err != nil {
		return nil, nodeOperationFailure(ctx, "read resolution "+nodeID.String(), err)
	}

	if len(encoded) == 0 {
		return nil, nil
	}

	var resolved node.Resolve
	if err := json.Unmarshal(encoded, &resolved); err != nil {
		return nil, nodeOperationFailure(ctx, "unmarshal resolve", err)
	}

	return &resolved, nil
}

// Resolve returns the org / type context for any node UUID.
//
// The caller can look up the organization without reading the view.
//
//   - A missing resolution record returns ErrNotFound.
func (s *ViewStore) Resolve(
	ctx context.Context,
	nodeID uuid.UUID,
) (*node.Resolve, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.view.resolve")(&operationErr)
	r, operationErr := s.resolve(ctx, nodeID)

	return r, operationErr
}

func (s *ViewStore) get(ctx context.Context, nodeID uuid.UUID) (*node.View, error) {
	var encoded []byte
	err := readWithRetries(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			resolve, err := readResolution(ctx, transaction, nodeID)
			if err != nil {
				return err
			}

			if resolve == nil {
				encoded = nil

				return nil
			}

			key := fdb.Key(nodeViewKey(resolve.OrgID, resolve.NodeType, nodeID))
			encoded, err = transaction.Get(key).Get()
			if err != nil {
				return nodeOperationFailure(ctx, "read view "+nodeID.String(), err)
			}

			return nil
		},
	)
	if err != nil {
		return nil, nodeOperationFailure(ctx, "view get", classifyStorageTimeout(err))
	}

	if len(encoded) == 0 {
		return nil, nil
	}

	var view node.View
	if err := json.Unmarshal(encoded, &view); err != nil {
		return nil, nodeOperationFailure(ctx, "unmarshal view", err)
	}

	return &view, nil
}

func (s *ViewStore) resolve(
	ctx context.Context,
	nodeID uuid.UUID,
) (*node.Resolve, error) {
	var result *node.Resolve
	err := readWithRetries(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			var readErr error
			result, readErr = readResolution(ctx, transaction, nodeID)

			return readErr
		},
	)
	if err != nil {
		return nil, err
	}

	if result == nil {
		return nil, domain.ErrNotFound
	}

	return result, nil
}
