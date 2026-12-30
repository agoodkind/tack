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

func (r *Resolver) resolveScopeReference(
	ctx context.Context,
	parent *node.View,
	level ScopeLevel,
	ref string,
) (*node.View, error) {
	nodeType := r.typeIndex[level.TypeKey]
	if nodeType == nil {
		failure := fmt.Errorf("node type %q: %w", level.TypeKey, domain.ErrNotFound)
		slog.ErrorContext(
			ctx,
			"mcp.scope_reference_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return nil, failure
	}

	nodeID, err := r.resolveNodeUnderParent(ctx, parent, nodeType, ref)
	if err != nil {
		return nil, err
	}

	view, err := r.reader.Get(ctx, nodeID)
	if err != nil {
		failure := fmt.Errorf("read scope node %s: %w", nodeID, err)
		slog.ErrorContext(
			ctx,
			"mcp.scope_reference_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return nil, failure
	}

	if view == nil {
		return nil, domain.ErrNotFound
	}

	return view, nil
}

func (r *Resolver) resolveNodeUnderParent(
	ctx context.Context,
	parent *node.View,
	nodeType *node.Type,
	ref string,
) (uuid.UUID, error) {
	if nodeID, err := uuid.Parse(ref); err == nil {
		view, err := r.reader.Get(ctx, nodeID)
		if err != nil {
			failure := fmt.Errorf("read scope node %s: %w", nodeID, err)
			slog.ErrorContext(
				ctx,
				"mcp.child_resolution_failed",
				slog.Any("err", errors.Unwrap(failure)),
			)

			return uuid.Nil, failure
		}

		if view != nil && view.NodeType == nodeType.TypeKey &&
			viewBelongsToScope(ctx, r, view, parent.ID) {
			return nodeID, nil
		}

		return uuid.Nil, domain.ErrNotFound
	}

	switch nodeType.Reference.Strategy {
	case node.ReferenceUUIDOnly:
		return uuid.Nil, invalidTypedNodeIDError(nodeType, ref)
	case node.ReferenceDirectProperty:
		return r.resolveDirectNodeUnderParent(ctx, parent, nodeType, ref)
	case node.ReferenceScopedSequence:
		nodeID, err := r.ResolveTypedNodeID(ctx, nodeType, ref)
		if err != nil {
			return uuid.Nil, err
		}

		view, err := r.reader.Get(ctx, nodeID)
		if err != nil {
			failure := fmt.Errorf("read scope node %s: %w", nodeID, err)
			slog.ErrorContext(
				ctx,
				"mcp.child_resolution_failed",
				slog.Any("err", errors.Unwrap(failure)),
			)

			return uuid.Nil, failure
		}

		if viewBelongsToScope(ctx, r, view, parent.ID) {
			return nodeID, nil
		}

		return uuid.Nil, domain.ErrNotFound
	case node.ReferenceScopedProperty:
		if strings.Contains(ref, scopedNodeRefSeparator) {
			nodeID, err := r.ResolveTypedNodeID(ctx, nodeType, ref)
			if err != nil {
				return uuid.Nil, err
			}

			view, err := r.reader.Get(ctx, nodeID)
			if err != nil {
				failure := fmt.Errorf("read scope node %s: %w", nodeID, err)
				slog.ErrorContext(
					ctx,
					"mcp.child_resolution_failed",
					slog.Any("err", errors.Unwrap(failure)),
				)

				return uuid.Nil, failure
			}

			if viewBelongsToScope(ctx, r, view, parent.ID) {
				return nodeID, nil
			}

			return uuid.Nil, domain.ErrNotFound
		}

		propName := strings.TrimSpace(nodeType.Reference.Property)
		if propName == "" {
			return uuid.Nil, domain.ErrInvalidArgument
		}

		return r.resolveNodeWithinScope(
			ctx,
			parent.OrgID,
			parent.ID,
			nodeType.TypeKey,
			propName,
			ref,
		)
	default:
		return uuid.Nil, invalidTypedNodeIDError(nodeType, ref)
	}
}

func (r *Resolver) resolveDirectNodeUnderParent(
	ctx context.Context,
	parent *node.View,
	nodeType *node.Type,
	ref string,
) (uuid.UUID, error) {
	propName := strings.TrimSpace(nodeType.Reference.Property)
	if propName == "" {
		return uuid.Nil, domain.ErrInvalidArgument
	}

	matches := map[uuid.UUID]struct{}{}

	for _, rawValue := range referenceLookupValues(ref) {
		children, err := r.nodes.ListByProperty(
			ctx,
			parent.OrgID,
			nodeType.TypeKey,
			propName,
			rawValue,
		)
		if err != nil {
			continue
		}

		for _, child := range children {
			if r.nodeBelongsToScope(ctx, child, parent.ID) {
				matches[child.ID] = struct{}{}
			}
		}
	}

	return uniqueMatch(matches, strings.ToLower(nodeType.Slug), ref)
}
