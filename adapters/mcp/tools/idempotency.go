package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
)

type mcpRequestMetadataKey struct{}

// MCPRequestMetadata stores transport-level identity that mcp-go does not
// expose on CallToolRequest.
type MCPRequestMetadata struct {
	RequestID string
	SessionID string
}

// WithMCPRequestMetadata stores transport-level request identity in
// context.
//
// Tool handlers can read the request and session IDs from that context.
//
//	RequestID: "request-1"
func WithMCPRequestMetadata(ctx context.Context, metadata MCPRequestMetadata) context.Context {
	return context.WithValue(ctx, mcpRequestMetadataKey{}, metadata)
}

type createIdempotencyInput struct {
	ToolName       string
	NodeTypeKey    string
	EntryPointSlug string
	Name           string
	ParentID       uuid.UUID
	ScopeID        uuid.UUID
	UserID         uuid.UUID
	Props          map[string]json.RawMessage
	Args           argMap
}

func createIdempotency(
	ctx context.Context,
	req mcpmcp.CallToolRequest,
	input createIdempotencyInput,
) (string, string, string, error) {
	fingerprint, err := createFingerprint(input)
	if err != nil {
		return "", "", "", err
	}

	if explicit := optionalString(input.Args, "idempotency_key"); explicit != "" {
		return explicit, fingerprint, "explicit", nil
	}

	operationID := operationIDFromMeta(req)
	sessionID := sessionIDFromRequest(ctx, req)
	if operationID == "" && sessionID != "" {
		operationID = operationIDFromContext(ctx)
	}

	if operationID == "" {
		return "", fingerprint, "", nil
	}

	return fmt.Sprintf(
		"mcp:%s:%s:%s:%s",
		input.UserID,
		input.ToolName,
		sessionID,
		operationID,
	), fingerprint, "mcp", nil
}

func createFingerprint(input createIdempotencyInput) (string, error) {
	payload := struct {
		ToolName       string                     `json:"tool_name"`
		NodeTypeKey    string                     `json:"node_type_key"`
		EntryPointSlug string                     `json:"entry_point_slug"`
		Name           string                     `json:"name"`
		ParentID       string                     `json:"parent_id"`
		ScopeID        string                     `json:"scope_id"`
		Props          map[string]json.RawMessage `json:"props"`
	}{
		ToolName:       input.ToolName,
		NodeTypeKey:    input.NodeTypeKey,
		EntryPointSlug: input.EntryPointSlug,
		Name:           input.Name,
		ParentID:       input.ParentID.String(),
		ScopeID:        input.ScopeID.String(),
		Props:          input.Props,
	}
	if payload.Props == nil {
		payload.Props = map[string]json.RawMessage{}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		failure := fmt.Errorf("marshal idempotency fingerprint: %w", err)
		slog.Error("mcp.fingerprint_failed", slog.Any("err", errors.Unwrap(failure)))

		return "", failure
	}

	sum := sha256.Sum256(body)

	return hex.EncodeToString(sum[:]), nil
}

func operationIDFromMeta(req mcpmcp.CallToolRequest) string {
	if req.Params.Meta == nil {
		return ""
	}

	if value, ok := req.Params.Meta.AdditionalFields["tackOperationID"]; ok {
		return fmt.Sprint(value)
	}

	return ""
}

func operationIDFromContext(ctx context.Context) string {
	metadata, _ := MCPRequestMetadataFromContext(ctx)

	return metadata.RequestID
}

func sessionIDFromRequest(ctx context.Context, req mcpmcp.CallToolRequest) string {
	sessionID := req.Header.Get("Mcp-Session-Id")
	if sessionID != "" {
		return sessionID
	}

	metadata, _ := MCPRequestMetadataFromContext(ctx)

	return metadata.SessionID
}
