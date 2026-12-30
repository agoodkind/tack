package tools

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

func stampAuditOrg(ctx context.Context, orgID uuid.UUID) {
	if orgID == uuid.Nil {
		return
	}

	audit.SetScopeFields(
		ctx,
		audit.Scope{
			OrgID:       orgID,
			WorkspaceID: uuid.UUID{},
			ScopeID:     uuid.UUID{},
			ParentID:    uuid.UUID{},
		},
	)
}

func stampAuditEntryPoint(ctx context.Context, view *node.View) {
	if view == nil {
		return
	}

	audit.SetScopeFields(
		ctx,
		audit.Scope{
			OrgID:       view.OrgID,
			WorkspaceID: view.ID,

			ScopeID:  uuid.UUID{},
			ParentID: uuid.UUID{},
		},
	)
}

func stampAuditNodeView(ctx context.Context, view *node.View) {
	if view == nil {
		return
	}

	stampAuditOrg(ctx, view.OrgID)
}

func stampAuditNodeResolve(ctx context.Context, resolve *node.Resolve) {
	if resolve == nil {
		return
	}

	stampAuditOrg(ctx, resolve.OrgID)
}

// requireEntryPointArg resolves the entry point reference that get,
// update, and delete require. It reports the missing-argument message when
// the caller omitted it, so the cross-org check in
// stampAuditNodeInEntryPoint always has a workspace to compare against.
func requireEntryPointArg(
	ctx context.Context,
	args argMap,
	binding NodeTypeBinding,
) (*node.View, string, error) {
	if binding.Resolver == nil {
		return nil, "", nil
	}

	entryPointReference, ok := binding.Resolver.entryPointReference(args)
	if !ok {
		return nil, binding.Resolver.entryPointRequiredMessage(), nil
	}

	view, err := binding.Resolver.Workspace(ctx, entryPointReference)

	return view, "", err
}

func stampAuditNodeInEntryPoint(
	ctx context.Context,
	resolver *Resolver,
	entryPoint *node.View,
	view *node.View,
) error {
	if view == nil {
		return nil
	}

	if entryPoint != nil {
		if view.OrgID != entryPoint.OrgID ||
			!viewBelongsToScope(ctx, resolver, view, entryPoint.ID) {
			return domain.ErrNotFound
		}

		stampAuditEntryPoint(ctx, entryPoint)
	}

	stampAuditNodeView(ctx, view)

	return nil
}
