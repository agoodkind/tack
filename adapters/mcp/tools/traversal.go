package tools

import (
	"context"

	"github.com/google/uuid"
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
)

// routeTarget pairs the resolved Scope with the create Parent. ParentParam
// identifies the chosen leaf parameter when the route has leaves. Scope is
// an ancestor of Parent when the leaf chain has an alternative parent
// level.
type routeTarget struct {
	Scope       *node.View
	Parent      *node.View
	ParentParam string
}

// hasAlternativeParent reports whether Parent and Scope have different
// IDs.
func (target routeTarget) hasAlternativeParent() bool {
	return target.Parent.ID != target.Scope.ID
}

// createParentID returns Parent.ID when Parent and Scope have different
// IDs. It returns normalizedParentID otherwise.
func (target routeTarget) createParentID(normalizedParentID uuid.UUID) uuid.UUID {
	if target.hasAlternativeParent() {
		return target.Parent.ID
	}

	return normalizedParentID
}

// chooseLeaf returns a leaf when exactly one leaf has a nonempty scope
// reference, or nil otherwise.
func (route scopeRoute) chooseLeaf(args argMap) *scopeLeaf {
	var chosen *scopeLeaf

	for index := range route.Leaves {
		if optionalScopeReference(args, route.Leaves[index].Level) == "" {
			continue
		}

		if chosen != nil {
			return nil
		}

		chosen = &route.Leaves[index]
	}

	return chosen
}

// splitChain returns the chosen leaf's chain without levels that use leaf
// parameters. It reports whether it skipped any such alternative parent
// levels.
func (route scopeRoute) splitChain(chosen *scopeLeaf) ([]ScopeLevel, bool) {
	upper := make([]ScopeLevel, 0, len(chosen.Chain)+1)
	hasAlternative := false

	for _, level := range chosen.Chain {
		if route.isLeafParam(level.ParamName) {
			hasAlternative = true

			continue
		}

		upper = append(upper, level)
	}

	return upper, hasAlternative
}

// resolveLevels resolves each required scope reference from start in level
// order. It returns start when levels is empty and a tool error if a
// reference is missing or resolution fails.
func resolveLevels(
	ctx context.Context,
	binding NodeTypeBinding,
	start *node.View,
	levels []ScopeLevel,
	args argMap,
) (*node.View, *mcpmcp.CallToolResult) {
	current := start

	for _, level := range levels {
		reference, ok := requireScopeReference(args, level)
		if !ok {
			return nil, recoverableError(scopeReferenceRequiredMessage(level))
		}

		var err error
		current, err = binding.Resolver.ResolveScope(ctx, current, level, reference)
		if err != nil {
			return nil, classifyError(ctx, err)
		}
	}

	return current, nil
}

func resolveCreateTarget(
	ctx context.Context,
	binding NodeTypeBinding,
	workspace *node.View,
	route scopeRoute,
	args argMap,
) (routeTarget, *mcpmcp.CallToolResult) {
	if !route.hasLevels() {
		return routeTarget{Scope: workspace, Parent: workspace, ParentParam: ""}, nil
	}

	return resolveRouteScope(ctx, binding, workspace, route, args)
}

// resolveRouteScope resolves Scope and Parent and requires exactly one
// leaf when route has leaves. If the leaf chain has an alternative parent
// level, it derives Scope from Parent's ancestor at the deepest chain
// level.
func resolveRouteScope(
	ctx context.Context,
	binding NodeTypeBinding,
	workspace *node.View,
	route scopeRoute,
	args argMap,
) (routeTarget, *mcpmcp.CallToolResult) {
	if len(route.Leaves) == 0 {
		scope, early := resolveLevels(ctx, binding, workspace, route.Chain, args)
		if early != nil {
			return routeTarget{Scope: nil, Parent: nil, ParentParam: ""}, early
		}

		return routeTarget{Scope: scope, Parent: scope, ParentParam: ""}, nil
	}

	chosen := route.chooseLeaf(args)
	if chosen == nil {
		return routeTarget{
			Scope:       nil,
			Parent:      nil,
			ParentParam: "",
		}, recoverableError(route.exactlyOneMessage())
	}

	upper, hasAlternative := route.splitChain(chosen)
	parent, early := resolveLevels(ctx, binding, workspace, append(upper, chosen.Level), args)
	if early != nil {
		return routeTarget{Scope: nil, Parent: nil, ParentParam: ""}, early
	}

	target := routeTarget{Scope: parent, Parent: parent, ParentParam: chosen.Level.ParamName}
	if !hasAlternative {
		return target, nil
	}

	scope, err := binding.Resolver.ancestorOfType(ctx, parent, chosen.Chain[len(chosen.Chain)-1])
	if err != nil {
		return routeTarget{Scope: nil, Parent: nil, ParentParam: ""}, classifyError(ctx, err)
	}

	audit.SetScopeFields(
		ctx,
		audit.Scope{OrgID: uuid.Nil, WorkspaceID: uuid.Nil, ScopeID: scope.ID, ParentID: uuid.Nil},
	)
	target.Scope = scope

	return target, nil
}
