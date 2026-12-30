package tools

import (
	"context"

	"github.com/google/uuid"
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

// updateInput omits Properties on purpose. BindArguments cannot reliably
// preserve a stringified JSON payload through its mapstructure-style
// decoder across different MCP transports. The handler reads properties
// straight from the typed argMap and routes through parseProps. See
// TACK-165.
type updateInput struct {
	NodeID string  `json:"node_id"`
	Name   *string `json:"name,omitempty"`
}

func updateHandler(nodeType *node.Type, binding NodeTypeBinding) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpmcp.CallToolRequest) (*mcpmcp.CallToolResult, error) {
		var input updateInput
		if err := req.BindArguments(&input); err != nil {
			return recoverableError(err.Error()), nil
		}

		userID, err := mustUser(ctx)
		if err != nil {
			return unexpectedError(ctx, err), nil
		}

		args, err := bindArgs(req)
		if err != nil {
			return recoverableError(err.Error()), nil
		}

		entryPoint, missing, err := requireEntryPointArg(ctx, args, binding)
		if missing != "" {
			return recoverableError(missing), nil
		}

		if err != nil {
			return classifyError(ctx, err), nil
		}

		nodeID, err := binding.Resolver.ResolveTypedNodeID(ctx, nodeType, input.NodeID)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		rawProps, propsResult := parseToolProps(args["properties"])
		if propsResult != nil {
			return propsResult, nil
		}

		existing, err := binding.Reader.Get(ctx, nodeID)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		if existing == nil {
			return classifyError(ctx, domain.ErrNotFound), nil
		}

		if err := stampAuditNodeInEntryPoint(
			ctx,
			binding.Resolver,
			entryPoint,
			existing,
		); err != nil {
			return classifyError(ctx, err), nil
		}

		render := prepareUpdate(ctx, binding, existing)
		rawProps, defs, err := normalizeUpdateProps(ctx, binding, nodeType, existing, rawProps)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		// Refuse before the write, not only in the response.
		if !isAuthorized(ctx) {
			return permissionDenied(ctx), nil
		}

		view, err := binding.NodeSvc.Update(
			ctx,
			service.UpdateInput{
				NodeID:              nodeID,
				Name:                input.Name,
				Props:               rawProps,
				RelationshipChanges: node.RelationshipChanges{Add: nil, Remove: nil},
				ActorID:             userID,

				ScopeID: uuid.UUID{},
			},
		)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		changes := describeFieldChanges(
			render,
			writeChanges{
				Before:        existing,
				After:         view,
				Name:          input.Name,
				Props:         rawProps,
				ReferenceKeys: referenceKeysOf(defs),

				targets: nil,
			},
		)

		body, renderErr := renderWriteConfirmation(render, "Updated", view, changes)

		return markdownResponse(ctx, body, "", renderErr), nil
	}
}
