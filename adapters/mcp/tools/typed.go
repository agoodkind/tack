package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

const (
	scopedNodeRefSeparator = "::"
	maxParentDepth         = 32
)

// ResolveTypedNodeID resolves a node reference in the context of one node
// type. Typed resolution lets get/update/delete accept declared references
// and scoped references like "CLYDE::In Progress" without widening lookups
// across all types.
//
// The expected type restricts the references that the resolver accepts.
//
//	Issue reference: ENG-42
func (r *Resolver) ResolveTypedNodeID(
	ctx context.Context,
	nodeType *node.Type,
	input string,
) (uuid.UUID, error) {
	if nodeID, err := uuid.Parse(input); err == nil {
		if nodeType == nil {
			return r.resolveMemberNodeID(ctx, nodeID, "node", input)
		}

		kind := strings.ToLower(nodeType.Slug)
		resolve, err := r.reader.Resolve(ctx, nodeID)
		if err != nil || resolve == nil || resolve.NodeType != nodeType.TypeKey {
			failure := fmt.Errorf("%s %q: %w", kind, input, domain.ErrNotFound)
			slog.ErrorContext(
				ctx,
				"mcp.typed_reference_failed",
				slog.Any("err", errors.Unwrap(failure)),
			)

			return uuid.Nil, failure
		}

		if err := r.requireMembership(ctx, resolve.OrgID, kind, input); err != nil {
			return uuid.Nil, err
		}

		stampAuditNodeResolve(ctx, resolve)

		return nodeID, nil
	}

	if nodeType == nil {
		return r.ResolveNodeID(ctx, input)
	}

	switch nodeType.Reference.Strategy {
	case node.ReferenceDirectProperty:
		return r.resolveDirectReference(ctx, nodeType, input)
	case node.ReferenceScopedSequence:
		if strings.Contains(input, scopedNodeRefSeparator) {
			return r.resolveScopedReference(ctx, nodeType, nodeNameReferenceProperty, input)
		}

		return r.resolveSequenceNodeID(ctx, input, []string{nodeType.TypeKey})
	case node.ReferenceScopedProperty:
		return r.resolveScopedNodeReference(ctx, nodeType, input)
	case node.ReferenceUUIDOnly, "":
		return uuid.Nil, invalidTypedNodeIDError(nodeType, input)
	default:
		failure := fmt.Errorf(
			"unknown reference strategy %q for %s: %w",
			nodeType.Reference.Strategy,
			nodeType.Slug,
			domain.ErrInvalidArgument,
		)
		slog.ErrorContext(
			ctx,
			"mcp.typed_reference_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return uuid.Nil, failure
	}
}

// resolveSequenceNodeID resolves a sequence reference through the
// uniqueness index alone: one point read per workspace, no property scan.
// The repair backfilled a reference key for every templated node, so a
// miss means the reference names nothing, not that the node predates
// enforcement.
func (r *Resolver) resolveSequenceNodeID(
	ctx context.Context,
	input string,
	typeKeys []string,
) (uuid.UUID, error) {
	if _, _, err := r.parseSequenceReference(input, typeKeys); err != nil {
		return uuid.Nil, invalidReferenceError{
			err: fmt.Errorf(
				"invalid node_id %q: must be a UUID or sequence reference like TACK-65: %w",
				input,
				domain.ErrInvalidArgument,
			),
		}
	}

	userID, ok := auth.UserID(ctx)
	if !ok {
		return uuid.Nil, errUnauthenticated
	}

	workspaces, err := r.WorkspacesForUser(ctx, userID)
	if err != nil {
		return uuid.Nil, err
	}

	for _, workspace := range workspaces {
		nodeID, found, lookupErr := r.referenceKeyHolder(ctx, workspace.OrgID, typeKeys, input)
		if lookupErr != nil {
			return uuid.Nil, lookupErr
		}

		if found {
			return nodeID, nil
		}
	}

	failure := fmt.Errorf("reference %q: %w", input, domain.ErrNotFound)
	slog.ErrorContext(
		ctx,
		"mcp.sequence_resolution_failed",
		slog.Any("err", errors.Unwrap(failure)),
	)

	return uuid.Nil, failure
}
