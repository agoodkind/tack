package audit

// Verb identifies the recorded operation. Add new MCP-triggered verbs to
// ToolVerb as well. Coverage tests require a verb for each listed tool and
// an emitter for each declared verb. Stateless MCP does not record session
// boundaries (TACK-340).
type Verb string

const (
	authenticationVerbPrefix = "auth.token_"
	operatorAuthPrefix       = "ops.auth_token_"
	ledgerBootstrapPrefix    = "ops.ledger_bootstrap_"
)

const (
	// State changes must record synchronously without dropping events.

	// VerbNodeCreate records creation of a node.
	VerbNodeCreate Verb = "node.create"
	// VerbNodeUpdate records changes to a node.
	VerbNodeUpdate Verb = "node.update"
	// VerbNodeDelete records deletion of a node.
	VerbNodeDelete Verb = "node.delete"
	// VerbRelationshipAdd records a new relationship.
	VerbRelationshipAdd Verb = "relationship.add"
	// VerbRelationshipRemove records removal of a relationship.
	VerbRelationshipRemove Verb = "relationship.remove"
	// VerbRelationshipUpdate records replacement of an existing relationship
	// value.
	VerbRelationshipUpdate Verb = "relationship.update"
	// VerbPropertyDefCreate records a new property definition.
	VerbPropertyDefCreate Verb = "property_def.create"
	// VerbPropertyDefUpdate records changes to a property definition.
	VerbPropertyDefUpdate Verb = "property_def.update"
	// VerbPropertyDefDelete records removal of a property definition.
	VerbPropertyDefDelete Verb = "property_def.delete"
	// VerbNodeTypeCreate records a new node type.
	VerbNodeTypeCreate Verb = "node_type.create"
	// VerbNodeTypeUpdate records changes to a node type.
	VerbNodeTypeUpdate Verb = "node_type.update"
	// VerbNodeTypeDelete records deletion of a node type definition.
	VerbNodeTypeDelete Verb = "node_type.delete"
	// VerbSequenceCreate records the first stored sequence counter value.
	VerbSequenceCreate Verb = "sequence.create"
	// VerbSequenceUpdate records a sequence counter value change.
	VerbSequenceUpdate Verb = "sequence.update"
	// VerbNodeReferenceRename records a node reference change.
	VerbNodeReferenceRename Verb = "node.reference_rename"
	// VerbOrgMemberAdd records a new organization member.
	VerbOrgMemberAdd Verb = "org.member_add"
	// VerbOrgMemberRemove records removal of an organization member.
	VerbOrgMemberRemove Verb = "org.member_remove"
	// VerbOrgMemberRoleSet records a change to a member's role.
	VerbOrgMemberRoleSet Verb = "org.member_role_set"
	// VerbUserCreate records creation of an authenticated user.
	VerbUserCreate Verb = "user.create"

	// Auth verbs record authentication operations, including failures.

	// VerbAuthLoginSucceeded records a successful login.
	VerbAuthLoginSucceeded Verb = "auth.login_succeeded"
	// VerbAuthLoginFailed records a failed login.
	VerbAuthLoginFailed Verb = "auth.login_failed"
	// VerbAuthTokenCreate records creation of an API token.
	VerbAuthTokenCreate Verb = authenticationVerbPrefix + "create"
	// VerbAuthTokenRevoke records revocation of an API token.
	VerbAuthTokenRevoke Verb = authenticationVerbPrefix + "revoke"
	// VerbAuthTokenUsed records use of an API token.
	VerbAuthTokenUsed Verb = authenticationVerbPrefix + "used"
	// VerbAuthTokenRejected records rejection of an API token.
	VerbAuthTokenRejected Verb = authenticationVerbPrefix + "rejected"

	// Read-class verbs support batched recording with a write-ahead log.

	// VerbNodeRead records a request for one node.
	VerbNodeRead Verb = "node.read"
	// VerbNodeList records a request for a collection of nodes.
	VerbNodeList Verb = "node.list"
	// VerbNodeSearch records a search across nodes.
	VerbNodeSearch Verb = "node.search"
	// VerbWorkspaceList records a workspace listing.
	VerbWorkspaceList Verb = "workspace.list"
	// VerbWorkspaceDescribe records a request for workspace details.
	VerbWorkspaceDescribe Verb = "workspace.describe"
	// VerbMembersList records an organization member listing.
	VerbMembersList Verb = "members.list"
	// VerbPropertyDefsList records a property definition listing.
	VerbPropertyDefsList Verb = "property_def.list"
	// VerbPropsRead records a request for property values.
	VerbPropsRead Verb = "props.read"
	// VerbRelationshipList records a relationship listing.
	VerbRelationshipList Verb = "relationship.list"
	// VerbAuditRead records a request for ledger entries.
	VerbAuditRead Verb = "audit.read"
	// VerbAuditExport records an export of ledger entries.
	VerbAuditExport Verb = "audit.export"

	// VerbMCPToolInvoked records calls independently of their domain changes,
	// including tools without a semantic verb mapping. The other transport verbs
	// record resource reads and prompt calls independently of domain changes.
	VerbMCPToolInvoked Verb = "mcp.tool_invoked"
	// VerbMCPResourceRead records an MCP resource request.
	VerbMCPResourceRead Verb = "mcp.resource_read"
	// VerbMCPPromptInvoked records an MCP prompt request.
	VerbMCPPromptInvoked Verb = "mcp.prompt_invoked"

	// Audit verbs record operations on audit evidence itself.

	// VerbAuditDropped records a lost audit event.
	VerbAuditDropped Verb = "audit.dropped"
	// VerbAuditNotarized records a notarization of the ledger.
	VerbAuditNotarized Verb = "audit.notarized"
	// VerbAuditPIIRedacted records removal of personal information.
	VerbAuditPIIRedacted Verb = "audit.pii_redacted"
	// VerbAuditChainVerified records an audit chain verification.
	VerbAuditChainVerified Verb = "audit.chain_verified"

	// VerbServerServe records a server start and stop.
	VerbServerServe Verb = "server.serve"
	// VerbDatabaseMigrate records a database migration.
	VerbDatabaseMigrate Verb = "database.migrate"
	// VerbBootstrapSeed records an initial product seed.
	VerbBootstrapSeed Verb = "bootstrap.seed"
	// VerbAuditVerify records audit bundle verification.
	VerbAuditVerify Verb = "audit.verify"
	// VerbAuditSignersVerified records notarization checks against the valid
	// signer set.
	VerbAuditSignersVerified Verb = "audit.signers_verified"
	// VerbAuditKeyGenerate records audit signing key generation.
	VerbAuditKeyGenerate Verb = "audit.key_generate"
	// VerbAuditRolesSeed records audit role creation or rotation.
	VerbAuditRolesSeed Verb = "audit.roles_seed"
)
