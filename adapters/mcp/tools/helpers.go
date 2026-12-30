package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	"goodkind.io/tack/core/auth"
)

// argMap maps tool argument names to raw JSON values. Handlers decode
// individual arguments into concrete types instead of using any.
type argMap map[string]json.RawMessage

// bindArgs decodes the tool request arguments into argMap. Handlers read
// concrete values from this map instead of using any.
func bindArgs(req mcpmcp.CallToolRequest) (argMap, error) {
	var arguments argMap
	if err := req.BindArguments(&arguments); err != nil {
		wrapped := fmt.Errorf("bind arguments for tool %s: %w", req.Params.Name, err)
		slog.Error(
			"mcp.arguments.bind_failed",
			slog.String("tool", req.Params.Name),
			slog.Any("err", wrapped),
		)

		return nil, wrapped
	}

	return arguments, nil
}

// requireString reads a required string argument from argMap. It returns
// true only for nonempty strings. Callers return recoverableError when
// requireString returns false.
func requireString(args argMap, name string) (string, bool) {
	raw, ok := args[name]
	if !ok || len(raw) == 0 {
		return "", false
	}

	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false
	}

	if value == "" {
		return "", false
	}

	return value, true
}

// optionalString reads an optional string argument from argMap. It returns
// an empty string for missing arguments and values other than JSON
// strings. Filter fields use an empty string to omit the filter.
func optionalString(args argMap, name string) string {
	raw, ok := args[name]
	if !ok || len(raw) == 0 {
		return ""
	}

	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}

	return s
}

// parseProps decodes an object or JSON-encoded string into raw property
// values. Some MCP clients encode the inner JSON as a string (TACK-161,
// TACK-165). Empty input returns nil. Invalid input returns an error.
func parseProps(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err == nil {
		return m, nil
	}

	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		if value == "" {
			return nil, nil
		}

		return parseProps(json.RawMessage(value))
	}

	return nil, errPropertiesMustBeAJSONObjectLikeKeyValueOrAJSON
}

func mustUser(ctx context.Context) (uuid.UUID, error) {
	id, ok := auth.UserID(ctx)
	if !ok {
		return uuid.Nil, errUnauthenticated
	}

	return id, nil
}
