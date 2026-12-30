package tools

import (
	"context"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
)

// prepareUpdate records the target before the write. The audit event
// identifies the node even when an update or a reference setter fails.
func prepareUpdate(ctx context.Context, binding NodeTypeBinding, existing *node.View) *renderCtx {
	render := newRenderCtxWithTypes(ctx, binding.Reader, binding.Users, binding.Resolver.typeIndex)
	audit.SetAuditEntity(
		ctx,
		audit.Entity{
			Type:       "node",
			NodeType:   existing.NodeType,
			ID:         existing.ID,
			Identifier: identifierFor(existing, render),
			Name:       existing.Name,
		},
	)

	return render
}
