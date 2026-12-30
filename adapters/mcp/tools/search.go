package tools

import (
	"context"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/service"
)

// searchUnavailableText is the exact response of every call while public
// search is disabled.
const searchUnavailableText = "Search is temporarily unavailable."

// SearchRunner runs one authenticated ranked search call.
type SearchRunner interface {
	Search(ctx context.Context, request service.SearchRequest) (service.SearchPage, error)
}

// SearchBinding connects tack_search to ranked search. While Runner or
// Cursors is nil, every call returns the fixed unavailable response.
type SearchBinding struct {
	Runner  SearchRunner
	Cursors *SearchCursorCodec
}

// RegisterSearch registers the one tack_search tool. While the binding has
// no runner or no cursor codec, the handler returns the fixed unavailable
// response before it reads any argument. Otherwise the same registration
// runs ranked search. The schema offers no scope arguments because ranked
// search covers the whole entry point.
//
// The search request can restrict results to a node type.
//
//	Tool: tack_search
func RegisterSearch(server *mcpserver.MCPServer, nodes NodeTypeBinding, binding SearchBinding) {
	resolver := nodes.Resolver
	tool := mcpmcp.Tool{
		Name: "tack_search",
		Description: "tack_search runs a ranked search over the nodes under one workspace. " +
			"Each call returns at most 25 nodes. " +
			"Pass the returned cursor with the same workspace, query, and node_type to continue.",
		InputSchema: schema{
			Fields: append(
				entryPointSchemaFields(resolver),
				schemaField{
					Name: "query",
					Type: schemaString,
					Desc: "This argument is the search text.",
					Enum: nil,
				},
				schemaField{
					Name: "node_type",
					Type: schemaString,
					Desc: "This optional argument limits results to one node type key or slug.",
					Enum: nil,
				},
				schemaField{
					Name: searchCursorParam,
					Type: schemaString,
					Desc: "This optional argument accepts the cursor that the previous page returned.",
					Enum: nil,
				},
			),
			Required: []string{resolver.EntryPointParamName(), "query"},
		}.toMCP(),
	}
	allowed := allowedArgNames(tool.InputSchema)
	handler := func(ctx context.Context, request mcpmcp.CallToolRequest) (
		*mcpmcp.CallToolResult,
		error,
	) {
		if binding.Runner == nil || binding.Cursors == nil {
			return searchUnavailable(ctx), nil
		}

		// A caller with no organization has no entry point type. Its schema
		// lists the entry argument as "_reference", and argument validation
		// rejects any other entry argument as unknown.
		if !resolver.HasEntryPoint() {
			return permissionDenied(ctx), nil
		}

		if err := rejectUnknownArgs(request, tool.Name, allowed); err != nil {
			return recoverableError(err.Error()), nil
		}

		return runSearch(ctx, request, nodes, binding), nil
	}
	server.AddTool(tool, wrapToolHandler(tool.Name, handler))
}

// searchUnavailable returns the fixed unavailable response and records the
// search_unavailable failure for the request's audit events.
func searchUnavailable(ctx context.Context) *mcpmcp.CallToolResult {
	noteOutcome(
		ctx,
		audit.OutcomeFailed,
		"search_unavailable",
		"the search backend could not answer the request",
	)

	return searchUnavailableResult()
}

// searchRecordingFailed records a failed read outcome with the code
// audit_recording_failed and returns the temporary unavailable response.
func searchRecordingFailed(ctx context.Context) *mcpmcp.CallToolResult {
	noteOutcome(
		ctx,
		audit.OutcomeFailed,
		"audit_recording_failed",
		"the search could not save required audit evidence",
	)

	return searchUnavailableResult()
}

func searchUnavailableResult() *mcpmcp.CallToolResult {
	return &mcpmcp.CallToolResult{
		IsError: true,
		Content: []mcpmcp.Content{
			mcpmcp.TextContent{Type: textContent, Text: searchUnavailableText},
		},
	}
}

// HasEntryPoint reports whether the caller's organizations define an entry
// point node type. A caller with no organization has none.
//
// A missing entry point prevents reference lookups.
//
//	Missing entry point -> false
func (r *Resolver) HasEntryPoint() bool {
	return r.entryPointSlug != ""
}
