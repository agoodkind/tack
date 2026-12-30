package tools

import (
	"fmt"
	"strings"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	"goodkind.io/tack/core/domain/node"
)

func listTool(
	nodeType *node.Type,
	plural string,
	route scopeRoute,
	epParam string,
	resolver *Resolver,
) mcpmcp.Tool {
	fields := append([]schemaField{}, entryPointSchemaFields(resolver)...)
	fields = append(
		fields,
		schemaField{
			Name: "filters",
			Type: schemaObject,
			Desc: "Optional exact property filters keyed by property name or reference " +
				"alias, for example {\"state\": \"TACK::In Progress\"} or {\"priority\": " +
				"\"high\"}.",

			Enum: nil,
		},
	)
	fields = append(fields, pageSchemaFields()...)
	fields = append(fields, route.schemaFields(resolver)...)

	return mcpmcp.Tool{
		Name:        "tack_list_" + plural,
		Description: listToolDescription(nodeType, plural, route, epParam, resolver),
		InputSchema: schema{
			Fields:   fields,
			Required: append([]string{epParam}, route.requiredParams()...),
		}.toMCP(),
	}
}

func createTool(
	nodeType *node.Type,
	slug string,
	route scopeRoute,
	epParam string,
	resolver *Resolver,
) mcpmcp.Tool {
	fields := append([]schemaField{}, entryPointSchemaFields(resolver)...)
	fields = append(
		fields,
		schemaField{
			Name: nameFieldKey,
			Type: schemaString,
			Desc: fmt.Sprintf("Name for the new %s.", strings.ToLower(nodeType.Name)),

			Enum: nil,
		},
		schemaField{
			Name: "properties",
			Type: schemaObject,
			Desc: "Property values keyed by name",
			Enum: nil,
		},
	)
	fields = append(fields, route.schemaFields(resolver)...)

	return mcpmcp.Tool{
		Name:        "tack_create_" + slug,
		Description: createToolDescription(nodeType, route, epParam, resolver),
		InputSchema: schema{
			Fields:   fields,
			Required: append([]string{epParam, nameFieldKey}, route.requiredParams()...),
		}.toMCP(),
	}
}

// nodeIDSchema is the get, update, and delete input. The entry point
// reference is required alongside node_id so the handler always checks
// that the node lies under a workspace the caller can name.
func nodeIDSchema(entryPointParam string, resolver *Resolver) schema {
	fields := []schemaField{
		{
			Name: nodeIDField,
			Type: schemaString,
			Desc: "",
			Enum: nil,
		},
	}
	required := []string{nodeIDField}
	if entryPointParam != "" {
		fields = append(fields, entryPointSchemaFields(resolver)...)
		required = append(required, entryPointParam)
	}

	return schema{Fields: fields, Required: required}
}

func getTool(
	nodeType *node.Type,
	slug string,
	entryPointParam string,
	resolver *Resolver,
) mcpmcp.Tool {
	description := fmt.Sprintf("Gets a %s by UUID.", nodeType.Name)
	switch nodeType.Reference.Strategy {
	case node.ReferenceUUIDOnly:
		description = fmt.Sprintf("Gets a %s by UUID.", nodeType.Name)
	case node.ReferenceScopedSequence:
		description = fmt.Sprintf(
			"Gets a %s by UUID or sequence reference like TACK-65.",
			nodeType.Name,
		)
	case node.ReferenceScopedProperty:
		description = fmt.Sprintf(
			"Gets a %s by UUID or scoped reference like PROJECT::Name.",
			nodeType.Name,
		)
	case node.ReferenceDirectProperty:
		description = fmt.Sprintf("Gets a %s by UUID or declared reference.", nodeType.Name)
	}

	return mcpmcp.Tool{
		Name:        "tack_get_" + slug,
		Description: description,
		InputSchema: nodeIDSchema(entryPointParam, resolver).toMCP(),
	}
}

func updateTool(
	nodeType *node.Type,
	slug string,
	entryPointParam string,
	resolver *Resolver,
) mcpmcp.Tool {
	base := nodeIDSchema(entryPointParam, resolver)

	return mcpmcp.Tool{
		Name:        "tack_update_" + slug,
		Description: fmt.Sprintf("Updates a %s. Only provided fields change.", nodeType.Name),
		InputSchema: schema{
			Fields: append(
				base.Fields,
				schemaField{
					Name: nameFieldKey,
					Type: schemaString,
					Desc: "",
					Enum: nil,
				},
				schemaField{
					Name: "properties",
					Type: schemaObject,
					Desc: "",
					Enum: nil,
				},
			),
			Required: base.Required,
		}.toMCP(),
	}
}

func deleteTool(
	nodeType *node.Type,
	slug string,
	entryPointParam string,
	resolver *Resolver,
) mcpmcp.Tool {
	return mcpmcp.Tool{
		Name:        "tack_delete_" + slug,
		Description: fmt.Sprintf("Deletes a %s.", nodeType.Name),
		InputSchema: nodeIDSchema(entryPointParam, resolver).toMCP(),
	}
}
