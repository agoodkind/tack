package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	mcpmcp "github.com/mark3labs/mcp-go/v2/mcp"
	mcpserver "github.com/mark3labs/mcp-go/v2/server"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

// resolveRelationshipTarget resolves the target side of a relationship. A
// target that is a node must lie in one of the caller's orgs, like any
// other node reference. A UUID that names no node is accepted as an opaque
// target, because relationships such as assigned_to and watches point at
// user ids, which are not nodes; no data is read through such a target.
func (r *Resolver) resolveRelationshipTarget(ctx context.Context, input string) (uuid.UUID, error) {
	nodeID, err := uuid.Parse(input)
	if err != nil {
		return r.ResolveNodeID(ctx, input)
	}

	resolve, err := r.reader.Resolve(ctx, nodeID)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && resolve == nil) {
		return nodeID, nil
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"resolver.relationship_target_failed",
			slog.String("input", input),
			slog.String("err", err.Error()),
		)

		return uuid.Nil, fmt.Errorf("resolve relationship target %q: %w", input, err)
	}

	if err := r.requireMembership(ctx, resolve.OrgID, "node", input); err != nil {
		return uuid.Nil, err
	}

	return nodeID, nil
}

func listRelationshipsHandler(
	rels node.RelationshipRepository,
	resolver *Resolver,
) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcpmcp.CallToolRequest) (*mcpmcp.CallToolResult, error) {
		args, err := bindArgs(req)
		if err != nil {
			return recoverableError(err.Error()), nil
		}

		nodeIn, ok := requireString(args, nodeIDField)
		if !ok {
			return recoverableError("node_id is required"), nil
		}

		direction := optionalString(args, "direction")
		relType := optionalString(args, relationTypeField)

		nodeID, err := resolver.ResolveNodeID(ctx, nodeIn)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		resolve, err := resolver.reader.Resolve(ctx, nodeID)
		if err != nil {
			return classifyError(ctx, err), nil
		}

		stampAuditNodeResolve(ctx, resolve)
		var relsOut []*node.Relationship
		if direction == "in" {
			relsOut, err = rels.ListByTarget(ctx, resolve.OrgID, nodeID, relType)
		} else {
			relsOut, err = rels.ListBySource(ctx, resolve.OrgID, nodeID, relType)
		}

		if err != nil {
			return classifyError(ctx, err), nil
		}

		render := newRenderCtxWithTypes(ctx, resolver.reader, nil, resolver.typeIndex)
		label := "outgoing"
		otherIsTarget := true
		if direction == "in" {
			label = "incoming"
			otherIsTarget = false
		}

		body, renderErr := renderRelationships(render, label, relsOut, otherIsTarget)

		return markdownResponse(ctx, body, "", renderErr), nil
	}
}
