package tools

import (
	"strings"

	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/core/service"
)

// NodeTypeBinding supplies dependencies for the per-type CRUD tools.
type NodeTypeBinding struct {
	NodeSvc      *service.NodeService
	Reader       node.Reader
	PropertyDefs node.PropertyDefRepository
	Resolver     *Resolver
	// Users is optional. When set, response renderers resolve creator and
	// assignee UUIDs to display names. When nil, the renderer falls back to
	// raw IDs.
	Users user.Repository
	// Relationships reads assigned_to relationships for nodes that the get and
	// list tools render. Every binding must set this field.
	Relationships node.RelationshipBatchLister
}

// RegisterNodeTools registers list/create/get/update/delete tools for a
// NodeType.
//
// The node type determines which operations the caller can use.
//
//	Tool: tack_list_issues
func RegisterNodeTools(
	server *mcpserver.MCPServer,
	nodeType *node.Type,
	binding NodeTypeBinding,
) {
	if nodeType.Features.Has(node.FeatureExcludeFromGenericTools) {
		return
	}

	slug := strings.ToLower(nodeType.Slug)
	plural := strings.ToLower(nodeType.PluralSlug)
	if plural == "" {
		plural = slug + "s"
	}

	route := binding.Resolver.ScopeRouteForType(nodeType)
	epParam := binding.Resolver.EntryPointParamName()
	ops := opSet(nodeType.AllowedOps)

	if _, ok := ops[node.OpList]; ok {
		registerTool(
			server,
			listTool(nodeType, plural, route, epParam, binding.Resolver),
			listHandler(nodeType, route, binding),
		)
	}

	if _, ok := ops[node.OpCreate]; ok {
		registerTool(
			server,
			createTool(nodeType, slug, route, epParam, binding.Resolver),
			createHandler(nodeType, route, binding),
		)
	}

	if _, ok := ops[node.OpRead]; ok {
		registerTool(
			server,
			getTool(nodeType, slug, epParam, binding.Resolver),
			getHandler(nodeType, binding),
		)
	}

	if _, ok := ops[node.OpUpdate]; ok {
		registerTool(
			server,
			updateTool(nodeType, slug, epParam, binding.Resolver),
			updateHandler(nodeType, binding),
		)
	}

	if _, ok := ops[node.OpDelete]; ok {
		registerTool(
			server,
			deleteTool(nodeType, slug, epParam, binding.Resolver),
			deleteHandler(nodeType, binding),
		)
	}
}

func opSet(ops []node.Op) map[node.Op]struct{} {
	m := make(map[node.Op]struct{}, len(ops))
	for _, op := range ops {
		m[op] = struct{}{}
	}

	return m
}
