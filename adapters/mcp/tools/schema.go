// Package tools defines typed schemas and responses for MCP tools.
// Registration converts each schema to the map format that mcp-go uses.
package tools

import (
	"maps"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
)

// schemaType enumerates the JSON-schema field types for tool input.
type schemaType string

const (
	schemaString  schemaType = "string"
	schemaObject  schemaType = "object"
	schemaInteger schemaType = "integer"
	schemaBoolean schemaType = "boolean"
)

// schemaField defines one field in a tool's input schema.
// Only string fields support an enumeration of permitted values.
type schemaField struct {
	Name string
	Type schemaType
	Desc string
	Enum []string
}

// schema is a typed builder for an MCP tool input schema. Call toMCP to
// convert at registration time. The any-typed result lives entirely inside
// mcp-go's ToolInputSchema.Properties field; Tack code outside this file
// never constructs that shape directly.
type schema struct {
	Fields   []schemaField
	Required []string
}

// toMCP converts the typed schema to mcp-go's ToolInputSchema. This is the
// single bridge point between Tack's typed builder and the external map
// shape mcp-go declares.
func (s schema) toMCP() mcpmcp.ToolInputSchema {
	props := make(mcpmcp.Params, len(s.Fields))
	for _, field := range s.Fields {
		spec := make(mcpmcp.Params)
		spec["type"] = string(field.Type)
		if field.Desc != "" {
			spec["description"] = field.Desc
		}

		if len(field.Enum) > 0 {
			spec["enum"] = field.Enum
		}

		// The SDK expects each nested schema to use an unnamed map.
		props[field.Name] = maps.Collect(maps.All(spec))
	}

	return mcpmcp.ToolInputSchema{
		Type:                 "object",
		Properties:           props,
		Required:             s.Required,
		AdditionalProperties: false,
	}
}
