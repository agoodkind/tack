package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
)

// registerTool wraps the handler with strict argument validation and
// wrapToolHandler, which records structured events and increments
// counters. Tool registration must use this function instead of s.AddTool.
// The service validates nested property keys through ValidateNodeProps.
func registerTool(
	server *mcpserver.MCPServer,
	tool mcpmcp.Tool,
	handler mcpserver.ToolHandlerFunc,
) {
	allowed := allowedArgNames(tool.InputSchema)
	strict := func(ctx context.Context, req mcpmcp.CallToolRequest) (*mcpmcp.CallToolResult, error) {
		if err := rejectUnknownArgs(req, tool.Name, allowed); err != nil {
			return recoverableError(err.Error()), nil
		}

		return handler(ctx, req)
	}
	server.AddTool(tool, wrapToolHandler(tool.Name, strict))
}

// allowedArgNames returns the top-level argument keys that the tool's
// input schema declares. The argument wrapper uses this set after
// registration.
func allowedArgNames(s mcpmcp.ToolInputSchema) map[string]struct{} {
	allowed := make(map[string]struct{}, len(s.Properties))
	for name := range s.Properties {
		allowed[name] = struct{}{}
	}

	return allowed
}

// rejectUnknownArgs rejects top-level argument keys outside allowed.
// It accepts empty arguments and requests containing only declared keys.
func rejectUnknownArgs(
	req mcpmcp.CallToolRequest,
	toolName string,
	allowed map[string]struct{},
) error {
	var args map[string]json.RawMessage
	if err := req.BindArguments(&args); err != nil {
		wrapped := fmt.Errorf("bind arguments for tool %s: %w", toolName, err)
		slog.Error(
			"mcp.arguments.bind_failed",
			slog.String("tool", toolName),
			slog.Any("err", wrapped),
		)

		return wrapped
	}

	if len(args) == 0 {
		return nil
	}

	unknown := make([]string, 0)

	for name := range args {
		if _, ok := allowed[name]; ok {
			continue
		}

		unknown = append(unknown, name)
	}

	if len(unknown) == 0 {
		return nil
	}

	sort.Strings(unknown)
	allowedList := sortedKeyList(allowed)

	return fmt.Errorf(
		"%w %s for tool %s; allowed: %s",
		errUnknownArgument,
		quoteAndJoin(unknown),
		toolName,
		strings.Join(allowedList, ", "),
	)
}

func sortedKeyList(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}

	sort.Strings(out)

	return out
}

func quoteAndJoin(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = fmt.Sprintf("%q", n)
	}

	return strings.Join(quoted, ", ")
}
