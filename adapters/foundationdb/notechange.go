package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"

	"goodkind.io/tack/core/domain/node"
)

func recordNodeChange(
	ctx context.Context,
	transaction fdb.Transaction,
	changes *mutationAudit,
	current *node.Node,
	source []byte,
	encoded []byte,
) error {
	if err := changes.record(nodeTarget(current), source, encoded); err != nil {
		return nodeOperationFailure(ctx, "record the change of node "+current.ID.String(), err)
	}

	return changes.append(ctx, transaction)
}
