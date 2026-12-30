package searchaccess

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// maxDependentPage bounds one page of hierarchy dependents.
const maxDependentPage = 100

// RelationshipReader reads bounded pages of the nodes at the other end of a
// node's relationships of one type. The policy reads only child_of edges.
type RelationshipReader interface {
	EdgesFrom(
		ctx context.Context,
		orgID uuid.UUID,
		sourceID uuid.UUID,
		relationType string,
		cursor string,
		limit int,
	) (node.IDPage, error)
	EdgesTo(
		ctx context.Context,
		orgID uuid.UUID,
		targetID uuid.UUID,
		relationType string,
		cursor string,
		limit int,
	) (node.IDPage, error)
}

// TypeReader reads one node type by its type key with bounded reads.
type TypeReader interface {
	TypeByKey(ctx context.Context, orgID uuid.UUID, typeKey string) (*node.Type, error)
}

// OrgScopeCompiler compiles an organization and entry-point grant into one
// opaque key. Each registered version encodes the same decision under its
// own key namespace. A rollout to another version replaces every key.
type OrgScopeCompiler struct {
	version       string
	reader        node.Reader
	types         TypeReader
	relationships RelationshipReader
}

// NewOrgScopeCompiler builds the production organization-scope compiler of
// one policy version.
//
// Each compiler uses a single version.
//
//	Version: "org-scope-v1"
func NewOrgScopeCompiler(
	version string,
	reader node.Reader,
	types TypeReader,
	relationships RelationshipReader,
) *OrgScopeCompiler {
	return &OrgScopeCompiler{
		version:       version,
		reader:        reader,
		types:         types,
		relationships: relationships,
	}
}

// Version returns this compiler's policy version.
//
// The default policy uses the stable key namespace.
//
//	"org-scope-v1"
func (c *OrgScopeCompiler) Version() string { return c.version }

// GrantKey encodes the opaque key that an organization and entry-point
// grant receives under this compiler's version.
//
// The key includes the policy version prefix.
//
//	v1:<base64 digest>
func (c *OrgScopeCompiler) GrantKey(orgID, entryPointID uuid.UUID) (string, error) {
	return EncodeKey(c.version, orgID[:], entryPointID[:])
}

// Dependents reads one bounded page of the hierarchy children of resourceID
// and returns their node IDs.
//
// A child is the source node of a child_of edge to resourceID.
//
//	parent -> [child A, child B]
func (c *OrgScopeCompiler) Dependents(
	ctx context.Context,
	orgID uuid.UUID,
	resourceID uuid.UUID,
	cursor string,
	limit int,
) (node.IDPage, error) {
	if c.reader == nil || c.types == nil || c.relationships == nil || limit < 1 ||
		limit > maxDependentPage {
		wrapped := validationError(
			fmt.Sprintf(
				"list hierarchy children of resource %s: policy dependencies and a limit between 1 and %d are required",
				resourceID,
				maxDependentPage,
			),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.dependents_invalid",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", resourceID.String()),
		)

		return node.IDPage{}, loggedAccessError{err: wrapped}
	}

	return c.children(ctx, orgID, resourceID, cursor, limit)
}

// ResourceAuthority reads the resource's organization from FoundationDB.
//
// The organization ID identifies the permission authority.
//
//	01950000-0000-7000-8000-000000000001
func (c *OrgScopeCompiler) ResourceAuthority(
	ctx context.Context,
	resourceID uuid.UUID,
) (uuid.UUID, error) {
	if c.reader == nil {
		wrapped := validationError(
			fmt.Sprintf("read search resource %s: node reader is unavailable", resourceID),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.authority_failed",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", resourceID.String()),
		)

		return uuid.Nil, loggedAccessError{err: wrapped}
	}

	resolved, err := c.reader.Resolve(ctx, resourceID)
	if err != nil {
		wrapped := fmt.Errorf("resolve search resource %s authority: %w", resourceID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.authority_failed",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", resourceID.String()),
		)

		return uuid.Nil, loggedAccessError{err: wrapped}
	}

	if resolved == nil || resolved.OrgID == uuid.Nil {
		wrapped := validationError(
			fmt.Sprintf(
				"resolve search resource %s authority: organization authority is missing",
				resourceID,
			),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.authority_failed",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", resourceID.String()),
		)

		return uuid.Nil, loggedAccessError{err: wrapped}
	}

	return resolved.OrgID, nil
}
