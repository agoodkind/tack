package datagen

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"goodkind.io/tack/adapters/tidb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/core/domain/user"
)

func bootstrapActors(
	ctx context.Context,
	users *tidb.UserRepo,
	tokens *tidb.TokenRepo,
	members *tidb.OrgMemberRepo,
	workspace *WorkspaceIdentity,
) error {
	for actorIndex := range workspace.Actors {
		actor := &workspace.Actors[actorIndex]
		stored, err := users.GetByEmail(ctx, actor.Email)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return loggedError(ctx, "qa datagen: get user "+actor.Email, err)
		}
		if stored == nil {
			stored, err = users.Create(
				ctx,
				&user.User{
					ID:          actor.UserID,
					Email:       actor.Email,
					DisplayName: actor.DisplayName,
					AvatarURL:   nil,
				},
			)
			if err != nil {
				return loggedError(ctx, "qa datagen: create user "+actor.Email, err)
			}
		}
		actor.UserID = stored.ID
		if err := members.AddMember(
			ctx,
			&org.Member{
				ID:     uuid.Nil,
				OrgID:  workspace.OrgID,
				UserID: stored.ID,
				Role:   20,
			},
		); err != nil {
			return loggedError(ctx, "qa datagen: add org member "+actor.Email, err)
		}
		if err := bootstrapToken(ctx, tokens, workspace.OrgID, stored.ID, actor); err != nil {
			return err
		}
	}
	return nil
}

// bootstrapToken skips creation when actor.RawToken validates. It creates the
// token when validation returns domain.ErrUnauthenticated and returns any other
// validation error.
func bootstrapToken(
	ctx context.Context,
	tokens *tidb.TokenRepo,
	orgID uuid.UUID,
	userID uuid.UUID,
	actor *Actor,
) error {
	_, err := tokens.Validate(ctx, actor.RawToken)
	if err == nil {
		return nil
	}
	if !errors.Is(err, domain.ErrUnauthenticated) {
		return loggedError(ctx, "qa datagen: validate token for "+actor.Email, err)
	}
	if _, err := tokens.Create(ctx, orgID, userID, actor.RawToken, "qa-datagen"); err != nil {
		return loggedError(ctx, "qa datagen: create token for "+actor.Email, err)
	}
	return nil
}

// expireToken uses TokenRepo.CreateExpiring to insert an expired token for the
// workspace's first actor. It sets the expiry during insertion because the
// application login cannot update api_tokens.
func expireToken(
	ctx context.Context,
	tokens *tidb.TokenRepo,
	raw string,
	workspace WorkspaceIdentity,
) error {
	expiresAt := clock.Now().UTC().Add(-expiredTokenAge)
	userID := workspace.Actors[0].UserID
	if _, err := tokens.CreateExpiring(
		ctx,
		workspace.OrgID,
		userID,
		raw,
		expiredTokenLabel,
		expiresAt,
	); err != nil {
		return loggedError(ctx, "qa datagen: create expired token", err)
	}
	return nil
}
