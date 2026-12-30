package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

func (r *Resolver) resolveDirectReference(
	ctx context.Context,
	nodeType *node.Type,
	input string,
) (uuid.UUID, error) {
	propName := strings.TrimSpace(nodeType.Reference.Property)
	if propName == "" {
		failure := fmt.Errorf(
			"%s reference property is empty: %w",
			nodeType.Slug,
			domain.ErrInvalidArgument,
		)
		slog.ErrorContext(
			ctx,
			"mcp.direct_reference_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return uuid.Nil, failure
	}

	workspaces, err := r.referenceSearchRoots(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	matches := map[uuid.UUID]struct{}{}
	matchedWorkspaces := map[uuid.UUID]*node.View{}

	for _, workspace := range workspaces {
		for _, rawValue := range referenceLookupValues(input) {
			children, err := r.nodes.ListByProperty(
				ctx,
				workspace.OrgID,
				nodeType.TypeKey,
				propName,
				rawValue,
			)
			if err != nil {
				continue
			}

			for _, child := range children {
				if !r.nodeBelongsToScope(ctx, child, workspace.ID) {
					continue
				}

				matches[child.ID] = struct{}{}
				matchedWorkspaces[child.ID] = workspace
			}
		}
	}

	nodeID, err := uniqueMatch(matches, strings.ToLower(nodeType.Slug), input)
	if err != nil {
		return uuid.Nil, err
	}

	stampAuditEntryPoint(ctx, matchedWorkspaces[nodeID])

	return nodeID, nil
}

func (r *Resolver) resolveScopedNodeReference(
	ctx context.Context,
	nodeType *node.Type,
	input string,
) (uuid.UUID, error) {
	propName := strings.TrimSpace(nodeType.Reference.Property)
	if propName == "" {
		failure := fmt.Errorf(
			"%s reference property is empty: %w",
			nodeType.Slug,
			domain.ErrInvalidArgument,
		)
		slog.ErrorContext(
			ctx,
			"mcp.scoped_reference_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return uuid.Nil, failure
	}

	return r.resolveScopedReference(ctx, nodeType, propName, input)
}
