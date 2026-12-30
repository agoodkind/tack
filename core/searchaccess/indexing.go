package searchaccess

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Index compiles one organization and entry-point pair without interpreting
// its key.
//
// The encoded key represents both IDs.
//
//	organization + entry point -> grant key
func (c *OrgScopeCompiler) Index(
	ctx context.Context,
	request IndexAccessRequest,
) (node.SearchAccess, error) {
	if request.Version != c.version || request.OrganizationID == uuid.Nil ||
		request.ResourceID == uuid.Nil || request.Generation < 0 {
		wrapped := errIndexSearchAccessInvalidVersionIdentityOrGeneration
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.index_invalid",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", request.ResourceID.String()),
		)

		return node.SearchAccess{}, loggedAccessError{err: wrapped}
	}

	authority, err := c.ResourceAuthority(ctx, request.ResourceID)
	if err != nil {
		return node.SearchAccess{}, err
	}

	if authority != request.OrganizationID {
		wrapped := validationError(
			fmt.Sprintf(
				"index search resource %s: organization authority mismatch",
				request.ResourceID,
			),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.authority_mismatch",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", request.ResourceID.String()),
		)

		return node.SearchAccess{}, loggedAccessError{err: wrapped}
	}

	entryPointID, err := c.entryPoint(ctx, request.OrganizationID, request.ResourceID)
	if err != nil {
		return node.SearchAccess{}, WithContext(
			"resolve search resource "+request.ResourceID.String()+" entry point",
			err,
		)
	}

	key, err := c.GrantKey(request.OrganizationID, entryPointID)
	if err != nil {
		wrapped := fmt.Errorf("encode search access for resource %s: %w", request.ResourceID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.key_encode_failed",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", request.ResourceID.String()),
		)

		return node.SearchAccess{}, loggedAccessError{err: wrapped}
	}

	access := node.SearchAccess{
		Versions:   []string{request.Version},
		Keys:       []string{key},
		Generation: request.Generation,
	}

	return access, nil
}
