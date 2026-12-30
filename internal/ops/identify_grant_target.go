package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"

	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/internal/clispec"
)

// resolveActAsTarget resolves the user and parent organization. It refuses
// unknown users, unknown parents, and users outside the parent's organization.
func resolveActAsTarget(
	ctx context.Context,
	deps actAsDeps,
	input actAsCreateInput,
) (actAsTarget, error) {
	none := actAsTarget{user: nil, orgID: uuid.Nil, parentID: uuid.Nil}
	email := strings.TrimSpace(input.Email)
	target, err := deps.users.GetByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		slog.WarnContext(ctx, "act_as.user_unknown", slog.String("email", email))

		return none, &opsError{message: fmt.Sprintf("no active user %q exists", email)}
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"act_as.user_lookup_failed",
			slog.String("email", email),
			slog.String("err", err.Error()),
		)

		return none, fmt.Errorf("look up user %q: %w", email, err)
	}

	parentID, err := uuid.Parse(strings.TrimSpace(input.ParentID))
	if err != nil {
		slog.WarnContext(
			ctx,
			"act_as.parent_invalid",
			slog.String("parent", input.ParentID),
			slog.String("err", err.Error()),
		)

		return none, fmt.Errorf("--parent must be a UUID: %w", err)
	}

	resolve, err := deps.reader.Resolve(ctx, parentID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"act_as.parent_lookup_failed",
			slog.String("parent_id", parentID.String()),
			slog.String("err", err.Error()),
		)

		return none, fmt.Errorf("resolve parent %s: %w", parentID, err)
	}

	if resolve == nil {
		slog.WarnContext(ctx, "act_as.parent_unknown", slog.String("parent_id", parentID.String()))

		return none, fmt.Errorf("parent %s: %w", parentID, domain.ErrNotFound)
	}

	orgIDs, err := deps.members.ListOrgIDsForUser(ctx, target.ID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"act_as.membership_lookup_failed",
			slog.String("user_id", target.ID.String()),
			slog.String("err", err.Error()),
		)

		return none, fmt.Errorf("list orgs for user %s: %w", email, err)
	}

	if !slices.Contains(orgIDs, resolve.OrgID) {
		slog.WarnContext(
			ctx,
			"act_as.membership_refused",
			slog.String("user_id", target.ID.String()),
			slog.String("org_id", resolve.OrgID.String()),
		)

		return none, userOutsideParentOrgError{
			Email:    email,
			OrgID:    resolve.OrgID,
			ParentID: parentID,
		}
	}

	return actAsTarget{user: target, orgID: resolve.OrgID, parentID: parentID}, nil
}

func writeActAsResult(
	ctx context.Context,
	sink clispec.ResultSink,
	result actAsCreateResult,
) error {
	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(ctx, "act_as.report_failed", slog.String("err", err.Error()))

		return fmt.Errorf("write the act-as report: %w", err)
	}

	return nil
}

type userOutsideParentOrgError struct {
	Email    string
	OrgID    uuid.UUID
	ParentID uuid.UUID
}

func (failure userOutsideParentOrgError) Error() string {
	return fmt.Sprintf(
		"user %q is not a member of org %s containing parent %s",
		failure.Email,
		failure.OrgID,
		failure.ParentID,
	)
}
