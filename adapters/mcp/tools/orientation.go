package tools

import (
	"context"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain/node"
)

// RegisterPrompts registers the orientation prompt. It mirrors the
// tack://getting-started resource so callers who prefer prompts over
// resources get the same content.
//
// The prompt introduces the available tools.
//
//	Prompt: tack_getting_started
func RegisterPrompts(
	s *mcpserver.MCPServer,
	resolver *Resolver,
	nodeTypes []*node.Type,
	propertyDefs []*node.PropertyDef,
) {
	s.AddPrompt(
		mcpmcp.Prompt{
			Name: "tack_getting_started",
			Description: "Orientation guide for Tack MCP. Read once per session before calling " +
				"any other Tack tool.",
		},
		func(_ context.Context, _ mcpmcp.GetPromptRequest) (*mcpmcp.GetPromptResult, error) {
			text, err := buildGettingStartedText(resolver, nodeTypes, propertyDefs)
			if err != nil {
				return nil, err
			}

			return &mcpmcp.GetPromptResult{
				Description: "Tack orientation",
				Messages: []mcpmcp.PromptMessage{
					{
						Role:    mcpmcp.RoleAssistant,
						Content: mcpmcp.TextContent{Type: textContent, Text: text},
					},
				},
			}, nil
		},
	)
}
