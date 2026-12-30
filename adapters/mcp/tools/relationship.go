package tools

import (
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/service"

	"goodkind.io/tack/core/domain/node"
)

// RegisterRelationship registers tack_add_relationship,
// tack_remove_relationship, and tack_list_relationships.
//
// RelationType accepts arbitrary strings. Seed data defines conventional
// values such as assigned_to, labeled_with, and child_of.
//
//	Relation type: assigned_to
func RegisterRelationship(
	server *mcpserver.MCPServer,
	svc *service.NodeService,
	rels node.RelationshipRepository,
	resolver *Resolver,
) {
	addRemove := schema{
		Fields: []schemaField{
			{
				Name: "source_id",
				Type: schemaString,
				Desc: "",
				Enum: nil,
			},
			{
				Name: relationTypeField,
				Type: schemaString,
				Desc: "",
				Enum: nil,
			},
			{
				Name: "target_id",
				Type: schemaString,
				Desc: "",
				Enum: nil,
			},
		},
		Required: []string{"source_id", relationTypeField, "target_id"},
	}.toMCP()

	registerTool(
		server,
		mcpmcp.Tool{
			Name: "tack_add_relationship",
			Description: "Adds a directed relationship between two nodes. relation_type is " +
				"free-form (e.g. assigned_to, labeled_with, child_of, watches).",
			InputSchema: addRemove,
		},
		addRelationshipHandler(svc, resolver),
	)

	registerTool(
		server,
		mcpmcp.Tool{
			Name:        "tack_remove_relationship",
			Description: "Removes a directed relationship between two nodes.",
			InputSchema: addRemove,
		},
		removeRelationshipHandler(svc, resolver),
	)

	registerTool(
		server,
		mcpmcp.Tool{
			Name: "tack_list_relationships",
			Description: "Lists relationships where the given node is source (direction=out) or " +
				"target (direction=in). Optional relation_type filter.",
			InputSchema: schema{
				Fields: []schemaField{
					{
						Name: nodeIDField,
						Type: schemaString,
						Desc: "",
						Enum: nil,
					},
					{
						Name: "direction",
						Type: schemaString,
						Enum: []string{"out", "in"},
						Desc: "",
					},
					{
						Name: relationTypeField,
						Type: schemaString,
						Desc: "",
						Enum: nil,
					},
				},
				Required: []string{nodeIDField},
			}.toMCP(),
		},
		listRelationshipsHandler(rels, resolver),
	)
}
