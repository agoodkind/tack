package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

// RegisterReferencePropertyTools registers convenience setters for
// UUID-valued properties that declare a reference target in PropertyDef
// metadata.
//
// The tool name includes the node type and property alias.
//
//	Tool: tack_set_issue_state
func RegisterReferencePropertyTools(
	server *mcpserver.MCPServer,
	binding NodeTypeBinding,
	nodeTypes []*node.Type,
	propertyDefs []*node.PropertyDef,
) {
	binding.Resolver.setterReferences = make(map[string]string)

	for _, nodeType := range nodeTypes {
		if nodeType.Features.Has(node.FeatureExcludeFromGenericTools) {
			continue
		}

		if _, found := opSet(nodeType.AllowedOps)[node.OpUpdate]; !found {
			continue
		}

		for _, def := range propertyDefs {
			if !referencePropertyAppliesToTool(def, nodeType, binding.Resolver.typeIndex) {
				continue
			}

			alias := referencePropertyAlias(def.Name)
			tool := referencePropertyTool(nodeType, def, alias, binding)
			binding.Resolver.setterReferences[tool.Name] = typeReferenceParamName(nodeType.Slug)
			registerTool(server, tool, referencePropertyHandler(nodeType, def, alias, binding))
		}
	}
}

func referencePropertyHandler(
	nodeType *node.Type,
	def *node.PropertyDef,
	alias string,
	binding NodeTypeBinding,
) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpmcp.CallToolRequest) (*mcpmcp.CallToolResult, error) {
		args, err := bindArgs(req)
		if err != nil {
			return recoverableError(err.Error()), nil
		}

		userID, err := mustUser(ctx)
		if err != nil {
			return unexpectedError(ctx, err), nil
		}

		parent, err := resolveToolParent(ctx, args, nodeType, binding)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		nodeParam := typeReferenceParamName(nodeType.Slug)
		reference, found := requireString(args, nodeParam)
		if !found {
			return recoverableError(nodeParam + " is required"), nil
		}

		valueRef, found := requireString(args, alias)
		if !found {
			return recoverableError(alias + " is required"), nil
		}

		nodeID, err := binding.Resolver.resolveNodeUnderParent(ctx, parent, nodeType, reference)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		existing, err := binding.Reader.Get(ctx, nodeID)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		render := prepareUpdate(ctx, binding, existing)
		props, defs, err := normalizeUpdateProps(
			ctx,
			binding,
			nodeType,
			existing,
			map[string]json.RawMessage{def.Name: mustRawString(valueRef)},
		)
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
				Name:                nil,
				Props:               props,
				RelationshipChanges: node.RelationshipChanges{Add: nil, Remove: nil},
				ActorID:             userID,
				ScopeID:             uuid.UUID{},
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
				Name:          nil,
				Props:         props,
				ReferenceKeys: referenceKeysOf(defs),
				targets:       nil,
			},
		)

		body, renderErr := renderWriteConfirmation(render, "Updated", view, changes)

		return markdownResponse(ctx, body, "", renderErr), nil
	}
}

func resolveToolParent(
	ctx context.Context,
	args argMap,
	nodeType *node.Type,
	binding NodeTypeBinding,
) (*node.View, error) {
	entryPointReference, found := binding.Resolver.entryPointReference(args)
	if !found {
		failure := fmt.Errorf(
			"%s: %w",
			binding.Resolver.entryPointRequiredMessage(),
			domain.ErrInvalidArgument,
		)
		slog.ErrorContext(
			ctx,
			"mcp.parent_resolution_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return nil, failure
	}

	parent, err := binding.Resolver.Workspace(ctx, entryPointReference)
	if err != nil {
		return nil, err
	}

	for _, level := range binding.Resolver.ScopeChainForType(nodeType) {
		reference, found := requireScopeReference(args, level)
		if !found {
			failure := fmt.Errorf(
				"%s: %w",
				scopeReferenceRequiredMessage(level),
				domain.ErrInvalidArgument,
			)
			slog.ErrorContext(
				ctx,
				"mcp.parent_resolution_failed",
				slog.Any("err", errors.Unwrap(failure)),
			)

			return nil, failure
		}

		parent, err = binding.Resolver.ResolveScope(ctx, parent, level, reference)
		if err != nil {
			return nil, err
		}
	}

	return parent, nil
}
