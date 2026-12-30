package tools

import (
	"context"
	"encoding/json"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain/node"
)

func listHandler(
	nodeType *node.Type,
	route scopeRoute,
	binding NodeTypeBinding,
) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpmcp.CallToolRequest) (*mcpmcp.CallToolResult, error) {
		args, err := bindArgs(req)
		if err != nil {
			return recoverableError(err.Error()), nil
		}

		entryPointReference, ok := binding.Resolver.entryPointReference(args)
		if !ok {
			return recoverableError(binding.Resolver.entryPointRequiredMessage()), nil
		}

		workspace, err := binding.Resolver.Workspace(ctx, entryPointReference)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		query := node.ListQuery{
			OrgID:            workspace.OrgID,
			NodeType:         nodeType.TypeKey,
			ByProperty:       nil,
			BySourceRelation: nil,
			ByTargetRelation: nil,
			CreatedAfter:     nil,
			CreatedBefore:    nil,
			PropFilters:      nil,
			Limit:            0,
			Cursor:           "",
		}

		target := routeTarget{Scope: workspace, Parent: workspace, ParentParam: ""}
		if route.hasLevels() {
			resolved, early := resolveRouteScope(ctx, binding, workspace, route, args)
			if early != nil {
				return early, nil
			}

			target = resolved
		}

		matchProperty, matchID := listMatch(nodeType, route, target)
		applyListScope(&query, matchProperty, matchID)
		propFilters, err := normalizeListFilters(
			ctx,
			binding,
			nodeType,
			workspace.OrgID,
			target.Scope.ID,
			args["filters"],
		)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		query.PropFilters = append(query.PropFilters, propFilters...)
		limit, cursor, err := pageArgs(args)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		query.Limit = limit
		query.Cursor = cursor

		page, err := binding.Reader.ListPage(ctx, query)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		plural := nodeType.PluralSlug
		if plural == "" {
			plural = nodeType.Slug + "s"
		}

		rc := newRenderCtxWithTypes(ctx, binding.Reader, binding.Users, binding.Resolver.typeIndex)
		if err := rc.loadAssignees(ctx, binding.Relationships, page.Views...); err != nil {
			return classifyError(ctx, err), nil
		}

		body, renderErr := renderListPage(rc, plural, page)

		return markdownResponse(ctx, body, "", renderErr), nil
	}
}

// parseToolProps converts the properties argument to raw JSON, tolerating
// payloads sent as a stringified JSON blob (see TACK-161). A parse failure
// maps to the client-facing error result so the handler returns a nil Go
// error, per the MCP handler contract.
func parseToolProps(raw json.RawMessage) (map[string]json.RawMessage, *mcpmcp.CallToolResult) {
	rawProps, err := parseProps(raw)
	if err != nil {
		return nil, recoverableError("invalid properties payload: " + err.Error())
	}

	return rawProps, nil
}
