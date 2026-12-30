package mcp

import (
	"slices"

	"goodkind.io/tack/core/audit"
)

const (
	mcpRoute = "/mcp"
	// maxOperationNameBytes limits the byte length of tool and prompt names
	// in read events.
	maxOperationNameBytes = 128
	// mcpMethodToolsCall is the JSON-RPC method that calls a tool.
	mcpMethodToolsCall = "tools/call"
	// workspaceListTool is the tool that lists the workspaces of every member
	// organization.
	workspaceListTool = "tack_list_workspaces"
)

// mcpMethod specifies the audit verb and organization source for one MCP
// method.
type mcpMethod struct {
	verb          audit.Verb
	organizations orgSource
}

// mcpMethods maps MCP methods to audit verbs for read events.
var mcpMethods = map[string]mcpMethod{
	"initialize": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"ping": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"tools/list": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgCaller,
	},
	"prompts/list": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"resources/list": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"resources/templates/list": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"notifications/initialized": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"notifications/cancelled": {
		verb:          audit.VerbMCPProtocolRead,
		organizations: orgSystem,
	},
	"prompts/get": {
		verb:          audit.VerbMCPPromptInvoked,
		organizations: orgCaller,
	},
	"resources/read": {
		verb:          audit.VerbMCPResourceRead,
		organizations: orgCaller,
	},
}

// RecordedMethods returns the MCP JSON-RPC methods that the request
// recorder records, sorted by name.
//
// RecordedMethods includes tool calls and skips protocol reads.
//
//	"tools/call"
func RecordedMethods() []string {
	methods := make([]string, 0, len(mcpMethods)+1)
	for method, definition := range mcpMethods {
		if definition.verb == audit.VerbMCPProtocolRead {
			continue
		}

		methods = append(methods, method)
	}

	methods = append(methods, mcpMethodToolsCall)
	slices.Sort(methods)

	return methods
}
