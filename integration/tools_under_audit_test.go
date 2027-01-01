//go:build runtimeaudit

package integration_test

import (
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

// coverageNodeType pairs a node type slug with the plural form that its list
// tool uses.
type coverageNodeType struct {
	slug, plural string
}

// coverageNodeTypes lists the node types that receive generated MCP tool cases
// in fixture creation order.
var coverageNodeTypes = []coverageNodeType{
	{"project", "projects"},
	{"state", "states"},
	{"label", "labels"},
	{"cycle", "cycles"},
	{"module", "modules"},
	{"epic", "epics"},
	{"issue", "issues"},
	{"comment", "comments"},
	{"activity", "activities"},
}

// addNodeToolCases adds create, get, list, update, and delete audit cases for
// each entry in coverageNodeTypes.
func addNodeToolCases(cases map[string]coverageCase) {
	for _, nodeType := range coverageNodeTypes {
		cases["mcp tool tack_create_"+nodeType.slug] = toolCase(
			"tack_create_"+nodeType.slug,
			audit.VerbNodeCreate,
			audit.OutcomeCompleted,
			func(t *testing.T, env *coverageEnv) map[string]any {
				return env.fixture(t).createArguments(nodeType.slug)
			},
		)
		cases["mcp tool tack_get_"+nodeType.slug] = toolCase(
			"tack_get_"+nodeType.slug,
			audit.VerbNodeRead,
			audit.OutcomeAttempted,
			func(t *testing.T, env *coverageEnv) map[string]any {
				return env.fixture(t).nodeArguments(nodeType.slug)
			},
		)
		cases["mcp tool tack_list_"+nodeType.plural] = toolCase(
			"tack_list_"+nodeType.plural,
			audit.VerbNodeList,
			audit.OutcomeAttempted,
			func(t *testing.T, env *coverageEnv) map[string]any {
				return env.fixture(t).scopeArguments(nodeType.slug)
			},
		)
		cases["mcp tool tack_update_"+nodeType.slug] = toolCase(
			"tack_update_"+nodeType.slug,
			audit.VerbNodeUpdate,
			audit.OutcomeCompleted,
			func(t *testing.T, env *coverageEnv) map[string]any {
				arguments := env.fixture(t).nodeArguments(nodeType.slug)
				arguments["name"] = "Coverage update " + uuid.NewString()[:8]
				return arguments
			},
		)
		cases["mcp tool tack_delete_"+nodeType.slug] = toolCase(
			"tack_delete_"+nodeType.slug,
			audit.VerbNodeDelete,
			audit.OutcomeCompleted,
			func(t *testing.T, env *coverageEnv) map[string]any {
				fixture := env.fixture(t)
				return map[string]any{
					"workspace_reference": env.server.workspace,
					"node_id":             fixture.create(t, nodeType.slug).String(),
				}
			},
		)
	}
}

// addMCPCases adds audit cases for MCP tools and protocol operations.
func addMCPCases(cases map[string]coverageCase) {
	addNodeToolCases(cases)
	addEpicScopeCase(cases)
	workspace := func(t *testing.T, env *coverageEnv) map[string]any {
		return map[string]any{"workspace_reference": env.server.workspace}
	}
	cases["mcp tool tack_list_workspaces"] = toolCase(
		"tack_list_workspaces",
		audit.VerbWorkspaceList,
		audit.OutcomeAttempted,
		func(*testing.T, *coverageEnv) map[string]any { return map[string]any{} },
	)
	cases["mcp tool tack_describe_workspace"] = toolCase(
		"tack_describe_workspace",
		audit.VerbWorkspaceDescribe,
		audit.OutcomeAttempted,
		workspace,
	)
	cases["mcp tool tack_list_members"] = toolCase(
		"tack_list_members",
		audit.VerbMembersList,
		audit.OutcomeAttempted,
		workspace,
	)
	cases["mcp tool tack_list_property_defs"] = toolCase(
		"tack_list_property_defs",
		audit.VerbPropertyDefsList,
		audit.OutcomeAttempted,
		workspace,
	)
	issueOnly := func(t *testing.T, env *coverageEnv) map[string]any {
		return map[string]any{"node_id": env.fixture(t).nodes["issue"].String()}
	}
	cases["mcp tool tack_get_properties"] = toolCase(
		"tack_get_properties",
		audit.VerbPropsRead,
		audit.OutcomeAttempted,
		issueOnly,
	)
	cases["mcp tool tack_list_relationships"] = toolCase(
		"tack_list_relationships",
		audit.VerbRelationshipList,
		audit.OutcomeAttempted,
		issueOnly,
	)
	cases["mcp tool tack_add_relationship"] = toolCase(
		"tack_add_relationship",
		audit.VerbRelationshipAdd,
		audit.OutcomeCompleted,
		func(t *testing.T, env *coverageEnv) map[string]any { return env.fixture(t).labelEdge(t) },
	)
	cases["mcp tool tack_remove_relationship"] = coverageCase{
		run: func(t *testing.T, env *coverageEnv) coverageEvidence {
			arguments := env.fixture(t).labelEdge(t)
			env.toolCall(t, "tack_add_relationship", arguments)
			evidence, _ := env.toolCall(t, "tack_remove_relationship", arguments)
			return evidence
		},
		verb:    audit.VerbRelationshipRemove,
		outcome: audit.OutcomeCompleted,
		check:   nil,
	}
	for _, setter := range []string{"issue", "epic"} {
		cases["mcp tool tack_set_"+setter+"_state"] = toolCase(
			"tack_set_"+setter+"_state",
			audit.VerbNodeUpdate,
			audit.OutcomeCompleted,
			func(t *testing.T, env *coverageEnv) map[string]any {
				return env.fixture(t).stateArguments(setter)
			},
		)
	}
	addSearchCase(cases)
	addProtocolCases(cases)
}
