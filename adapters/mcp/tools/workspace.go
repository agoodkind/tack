package tools

import (
	"context"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain/node"
)

// nodeTypeSummary is the per-NodeType payload returned by tack_describe_*.
// Mirrors the small subset of NodeType the MCP layer needs for command
// names, human names, features, and declared reference contracts without
// exposing the full NodeType struct, which includes org-internal fields
// like ID.
type nodeTypeSummary struct {
	Slug       string
	PluralSlug string
	Name       string
	Features   []string
	Reference  node.ReferenceConfig
	// ChildCount is the number of direct children of this type under the
	// described workspace, read one page deep. ChildCountMore is true when
	// more than ChildCount exist.
	ChildCount     int
	ChildCountMore bool
}

// RegisterWorkspace registers tack_list_workspaces and
// tack_describe_workspace
// using only generic primitives.
//
// The entry point determines the workspace tool names.
//
//	Tool: tack_list_workspaces
func RegisterWorkspace(
	server *mcpserver.MCPServer,
	reader node.Reader,
	resolver *Resolver,
	nodeTypes []*node.Type,
) {
	registerWorkspaceList(server, reader, resolver)

	registerTool(
		server,
		mcpmcp.Tool{
			Name:        "tack_describe_" + resolver.entryPointSlug,
			Description: "Describes a workspace: its node types and a count of direct children per node type.",
			InputSchema: schema{
				Fields:   entryPointSchemaFields(resolver),
				Required: []string{resolver.EntryPointParamName()},
			}.toMCP(),
		},
		func(ctx context.Context, req mcpmcp.CallToolRequest) (*mcpmcp.CallToolResult, error) {
			args, err := bindArgs(req)
			if err != nil {
				return recoverableError(err.Error()), nil
			}

			entryPointReference, ok := resolver.entryPointReference(args)
			if !ok {
				return recoverableError(resolver.entryPointRequiredMessage()), nil
			}

			workspace, err := resolver.Workspace(ctx, entryPointReference)
			if err != nil {
				return classifyError(ctx, err), nil
			}

			types := make([]nodeTypeSummary, 0, len(nodeTypes))
			for _, nodeType := range nodeTypes {
				if nodeType.OrgID != workspace.OrgID {
					continue
				}

				page, err := reader.ListPage(
					ctx,
					node.ListQuery{
						OrgID:      workspace.OrgID,
						NodeType:   nodeType.TypeKey,
						ByProperty: nil,
						ByTargetRelation: &node.RelationScan{
							NodeID:       workspace.ID,
							RelationType: node.RelChildOf,
						},
						BySourceRelation: nil,
						CreatedAfter:     nil,
						CreatedBefore:    nil,
						PropFilters:      nil,
						Limit:            maxListLimit,
						Cursor:           "",
					},
				)
				if err != nil {
					return classifyError(ctx, err), nil
				}

				types = append(
					types,
					nodeTypeSummary{
						Slug:           nodeType.Slug,
						PluralSlug:     nodeType.PluralSlug,
						Name:           nodeType.Name,
						Features:       []string(nodeType.Features),
						Reference:      nodeType.Reference,
						ChildCount:     len(page.Views),
						ChildCountMore: page.NextCursor != "",
					},
				)
			}

			rc := newRenderCtxWithTypes(ctx, reader, nil, resolver.typeIndex)

			body, renderErr := renderWorkspaceDescribe(rc, workspace, types)

			return markdownResponse(ctx, body, "", renderErr), nil
		},
	)
}
