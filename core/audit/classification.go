package audit

import "strings"

// stateChangeVerbs requires synchronous recording with product state
// changes. Operator commands declare their class in Spec.
var stateChangeVerbs = map[Verb]bool{
	VerbNodeCreate:          true,
	VerbNodeUpdate:          true,
	VerbNodeDelete:          true,
	VerbRelationshipAdd:     true,
	VerbRelationshipRemove:  true,
	VerbRelationshipUpdate:  true,
	VerbNodeTypeDelete:      true,
	VerbPropertyDefCreate:   true,
	VerbPropertyDefUpdate:   true,
	VerbPropertyDefDelete:   true,
	VerbNodeTypeCreate:      true,
	VerbNodeTypeUpdate:      true,
	VerbSequenceCreate:      true,
	VerbSequenceUpdate:      true,
	VerbOrgMemberAdd:        true,
	VerbOrgMemberRemove:     true,
	VerbOrgMemberRoleSet:    true,
	VerbUserCreate:          true,
	VerbAuthLoginSucceeded:  true,
	VerbAuthLoginFailed:     true,
	VerbAuthTokenCreate:     true,
	VerbAuthTokenRevoke:     true,
	VerbAuditPIIRedacted:    true,
	VerbSearchSessionCreate: true,
	VerbSearchSessionUpdate: true,
	VerbSearchSessionDelete: true,
}

// IsRead reports whether a verb falls outside the set of state changes.
//
// An unregistered verb counts as a read.
//
//	true
func IsRead(v Verb) bool { return !stateChangeVerbs[v] }

// staticToolVerb maps fixed MCP tool names to nonempty verbs. ToolVerb
// matches per-NodeType tools by prefix. The service commits state-change
// events in the FoundationDB transaction (TACK-173); the wrapper records
// them only without a committed staged row and records read-class events
// itself.
var staticToolVerb = map[string]Verb{
	"tack_list_workspaces":     VerbWorkspaceList,
	"tack_list_members":        VerbMembersList,
	"tack_list_property_defs":  VerbPropertyDefsList,
	"tack_get_properties":      VerbPropsRead,
	"tack_add_relationship":    VerbRelationshipAdd,
	"tack_remove_relationship": VerbRelationshipRemove,
	"tack_list_relationships":  VerbRelationshipList,
	"tack_search":              VerbNodeSearch,
	"tack_getting_started":     VerbMCPPromptInvoked,
}

// perTypePrefixVerb maps NodeType-derived prefixes to verbs, longest
// prefixes first.
var perTypePrefixVerb = []struct {
	Prefix string
	Verb   Verb
}{
	{"tack_describe_", VerbWorkspaceDescribe}, // tack_describe_<entry-point-slug>
	{"tack_list_", VerbNodeList},              // tack_list_<plural>
	{"tack_create_", VerbNodeCreate},          // tack_create_<slug>
	{"tack_get_", VerbNodeRead},               // tack_get_<slug>
	{"tack_update_", VerbNodeUpdate},          // tack_update_<slug>
	{"tack_set_", VerbNodeUpdate},             // tack_set_<slug>_<property>
	{"tack_delete_", VerbNodeDelete},          // tack_delete_<slug>
}

// ToolVerb returns the registered tool's verb and coverage status.
//
// An empty verb with true coverage means another layer records the event;
// the wrapper must not record it again.
//
//	"", false
func ToolVerb(toolName string) (Verb, bool) {
	if v, ok := staticToolVerb[toolName]; ok {
		return v, true
	}

	for _, p := range perTypePrefixVerb {
		if strings.HasPrefix(toolName, p.Prefix) {
			return p.Verb, true
		}
	}

	return "", false
}
