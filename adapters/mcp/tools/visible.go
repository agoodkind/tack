package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// WorkspacesForUser returns every workspace the user has access to.
//
// Membership limits the workspaces the caller can see.
//
//	Example workspace: Engineering
func (r *Resolver) WorkspacesForUser(
	ctx context.Context,
	userID uuid.UUID,
) ([]*node.View, error) {
	orgIDs, err := r.members.ListOrgIDsForUser(ctx, userID)
	if err != nil {
		failure := fmt.Errorf("list organizations for user %s: %w", userID, err)
		slog.ErrorContext(ctx, "mcp.workspace_list_failed", slog.Any("err", errors.Unwrap(failure)))

		return nil, failure
	}

	// Listing by user id alone is authorized by that id: every workspace
	// returned belongs to an org the user is a member of.
	markAuthorized(ctx)
	if len(orgIDs) == 1 {
		stampAuditOrg(ctx, orgIDs[0])
	}

	var all []*node.View

	for _, orgID := range orgIDs {
		views, err := r.reader.List(
			ctx,
			node.ListQuery{
				OrgID:    orgID,
				NodeType: r.entryPointTypeKey,

				ByProperty:       nil,
				BySourceRelation: nil,
				ByTargetRelation: nil,
				CreatedAfter:     nil,
				CreatedBefore:    nil,
				PropFilters:      nil,
				Limit:            0,
				Cursor:           "",
			},
		)
		if err != nil {
			continue
		}

		all = append(all, views...)
	}

	return all, nil
}

// ResolveNodeID accepts a UUID, a metadata-declared reference, or a
// sequence-style reference (e.g. "TACK-65"), and returns the node UUID. A
// UUID resolves only when it names a node in an org the caller belongs to;
// anything else reads as not found.
//
// A sequence reference combines the project and the sequence number.
//
//	"ENG-42"
func (r *Resolver) ResolveNodeID(ctx context.Context, input string) (uuid.UUID, error) {
	if id, err := uuid.Parse(input); err == nil {
		return r.resolveMemberNodeID(ctx, id, "node", input)
	}

	id, err := r.resolveSequenceNodeID(ctx, input, r.sequenceTypeKeys)
	if err == nil {
		return id, nil
	}

	var invalidArgument error
	if errors.Is(err, domain.ErrInvalidArgument) {
		invalidArgument = err
	}

	telemetry.IncResolverMiss(nodeIDField)
	projectReference, seqID, _ := ParseNodeIdentifier(input)
	telemetry.L(ctx).InfoContext(
		ctx,
		"resolver.node_id.miss",
		slog.String("input", input),
		slog.String("project_reference", projectReference),
		slog.Int("sequence_id", seqID),
		slog.String("err", err.Error()),
		slog.Int("scope_chain_depth", len(r.scopeChain)),
		slog.Int("sequence_types_tried", len(r.sequenceTypeKeys)),
	)
	if invalidArgument != nil {
		return uuid.Nil, invalidArgument
	}

	failure := fmt.Errorf("reference %q: %w", input, domain.ErrNotFound)
	slog.ErrorContext(ctx, "mcp.node_resolution_failed", slog.Any("err", errors.Unwrap(failure)))

	return uuid.Nil, failure
}

// resolveMemberNodeID resolves a UUID to its node and refuses with
// not-found unless the node's org is in the caller's membership. A UUID
// that names no node reads as not found too.
func (r *Resolver) resolveMemberNodeID(
	ctx context.Context,
	nodeID uuid.UUID,
	kind string,
	input string,
) (uuid.UUID, error) {
	resolve, err := r.reader.Resolve(ctx, nodeID)
	if err != nil || resolve == nil {
		telemetry.IncResolverMiss(nodeIDField)
		slog.WarnContext(
			ctx,
			"resolver.node_id.miss",
			slog.String("input", input),
			slog.String("kind", kind),
		)

		return uuid.Nil, fmt.Errorf("%s %q: %w", kind, input, domain.ErrNotFound)
	}

	if err := r.requireMembership(ctx, resolve.OrgID, kind, input); err != nil {
		return uuid.Nil, err
	}

	stampAuditNodeResolve(ctx, resolve)

	return nodeID, nil
}
