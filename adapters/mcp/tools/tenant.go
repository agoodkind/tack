package tools

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Workspace resolves an entry point reference to its NodeView by scanning
// the org-scoped node_by_property index for each org the authenticated
// user belongs to. This replaces the former global address_index lookup,
// which had no orgID component and was the root cause of the 2026-05-09
// parallel-org outage.
//
// The caller must have access to an organization containing the workspace.
//
//	Workspace reference: engineering
func (r *Resolver) Workspace(ctx context.Context, reference string) (*node.View, error) {
	if r.entryPointRefProp == "" {
		failure := fmt.Errorf(
			"%s reference %q: entry point type has no declared reference property: %w",
			r.entryPointSlug,
			reference,
			domain.ErrInvalidArgument,
		)
		slog.ErrorContext(
			ctx,
			"mcp.workspace_resolution_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return nil, failure
	}

	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, errUnauthenticated
	}

	orgIDs, err := r.members.ListOrgIDsForUser(ctx, userID)
	if err != nil {
		failure := fmt.Errorf("%s reference %q: list orgs: %w", r.entryPointSlug, reference, err)
		slog.ErrorContext(
			ctx,
			"mcp.workspace_resolution_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return nil, failure
	}

	for _, rawValue := range referenceLookupValues(reference) {
		for _, orgID := range orgIDs {
			matched, err := r.nodes.ListByProperty(
				ctx,
				orgID,
				r.entryPointTypeKey,
				r.entryPointRefProp,
				rawValue,
			)
			if err != nil {
				continue
			}

			for _, n := range matched {
				view, viewErr := r.reader.Get(ctx, n.ID)
				if viewErr != nil || view == nil {
					continue
				}

				// The match came from one of the caller's own orgs, so
				// membership is established by construction.
				markAuthorized(ctx)
				stampAuditEntryPoint(ctx, view)

				return view, nil
			}
		}
	}

	failure := fmt.Errorf("%s reference %q: %w", r.entryPointSlug, reference, domain.ErrNotFound)
	slog.ErrorContext(
		ctx,
		"mcp.workspace_resolution_failed",
		slog.Any("err", errors.Unwrap(failure)),
	)

	return nil, failure
}

// ResolveScope looks up a scope node through the node type's reference
// contract, scoped under the given parent.
//
// On miss this is a common debugging scenario in Tack. We log every miss
// at Info with the inputs that produced it so the next miss is diagnosable
// from one line.
//
// A parent limits the search to the requested scope.
//
//	Project reference: ENG
func (r *Resolver) ResolveScope(
	ctx context.Context,
	parent *node.View,
	level ScopeLevel,
	reference string,
) (*node.View, error) {
	view, err := r.resolveScopeReference(ctx, parent, level, reference)
	if err == nil && view != nil {
		if parent != nil && parent.NodeType == r.entryPointTypeKey {
			stampAuditEntryPoint(ctx, parent)
		}

		audit.SetScopeFields(
			ctx,
			audit.Scope{
				ScopeID:     view.ID,
				OrgID:       uuid.UUID{},
				WorkspaceID: uuid.UUID{},
				ParentID:    uuid.UUID{},
			},
		)

		return view, nil
	}

	telemetry.IncResolverMiss("scope")
	telemetry.L(ctx).InfoContext(
		ctx,
		"resolver.scope.miss",
		slog.String("level", level.TypeKey),
		slog.String("reference", reference),
		slog.String("parent_id", parent.ID.String()),
		slog.String("parent_type", parent.NodeType),
		slog.String("err", err.Error()),
	)
	// An ambiguous reference names several nodes; reporting it as not found
	// hides the candidates the caller needs to disambiguate (TACK-476).
	if errors.Is(err, domain.ErrInvalidArgument) {
		failure := fmt.Errorf("%s reference %q: %w", level.Slug, reference, err)
		slog.ErrorContext(
			ctx,
			"mcp.scope_resolution_failed",
			slog.Any("err", errors.Unwrap(failure)),
		)

		return nil, failure
	}

	failure := fmt.Errorf("%s reference %q: %w", level.Slug, reference, domain.ErrNotFound)
	slog.ErrorContext(ctx, "mcp.scope_resolution_failed", slog.Any("err", errors.Unwrap(failure)))

	return nil, failure
}
