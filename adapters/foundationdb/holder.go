package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// LookupReference returns the node owning a rendered reference.
//
// The organization and template scope the lookup.
//
//   - A reference such as TASK-42 identifies one node.
func (s *NodeStore) LookupReference(
	ctx context.Context,
	orgID uuid.UUID,
	templateName string,
	encoded string,
) (uuid.UUID, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.lookup_reference")(&operationErr)
	nodeID, operationErr := s.lookupReference(ctx, orgID, templateName, encoded)

	return nodeID, operationErr
}

func (s *NodeStore) lookupReference(
	ctx context.Context,
	orgID uuid.UUID,
	templateName string,
	encoded string,
) (uuid.UUID, error) {
	var nodeID uuid.UUID
	transaction, err := s.db.CreateTransaction()
	if err != nil {
		slog.ErrorContext(ctx, "node.reference.transaction_failed", slog.String("err", err.Error()))

		return uuid.Nil, fmt.Errorf(
			"create lookup transaction for reference %q and template %q: %w",
			encoded,
			templateName,
			err,
		)
	}
	defer transaction.Cancel()
	owner, err := transaction.Get(fdb.Key(nodeReferenceKey(orgID, templateName, encoded))).Get()
	if err != nil {
		slog.ErrorContext(ctx, "node.reference.lookup_failed", slog.String("err", err.Error()))

		return uuid.Nil, fmt.Errorf(
			"lookup reference %q for template %q: %w",
			encoded,
			templateName,
			err,
		)
	}

	if len(owner) == 0 {
		return uuid.Nil, nil
	}

	nodeID, err = uuid.Parse(string(owner))
	if err != nil {
		slog.ErrorContext(ctx, "node.reference.owner_invalid", slog.String("err", err.Error()))

		return uuid.Nil, fmt.Errorf(
			"parse holder for reference %q and template %q: %w",
			encoded,
			templateName,
			err,
		)
	}

	return nodeID, nil
}
