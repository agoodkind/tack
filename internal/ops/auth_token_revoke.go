package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/adapters/accounts"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/token"
	"goodkind.io/tack/internal/domain/user"
)

var errInvalidAuthTokenID = errors.New(
	"--id is not a token id; pass the id from token-list or token-create, never the bearer value",
)

// AuthTokenRevocation is what one revocation removed.
type AuthTokenRevocation struct {
	Token  *token.Token
	Holder *user.User
	OrgID  uuid.UUID
}

// RevokeAuthToken deletes a token and returns its account and organization.
//
// TokenRepo.Delete records the audit operation from ctx. The account lookup
// includes inactive users because their existing tokens still authenticate.
//
// After deactivating alex@example.test:
//   - RevokeAuthToken can still delete the account's token by its ID.
//   - A second revocation of that ID returns domain.ErrNotFound.
func RevokeAuthToken(
	ctx context.Context,
	repos *accounts.Repositories,
	tokenID uuid.UUID,
) (AuthTokenRevocation, error) {
	revocation, err := lookupAuthToken(ctx, repos, tokenID)
	if err != nil {
		return AuthTokenRevocation{}, err
	}

	if err := repos.Tokens.Delete(ctx, revocation.OrgID, tokenID); err != nil {
		slog.ErrorContext(
			ctx,
			"auth.token.revoke_failed",
			slog.String("token_id", tokenID.String()),
			slog.String("err", err.Error()),
		)

		return AuthTokenRevocation{}, fmt.Errorf("revoke token %s: %w", tokenID, err)
	}

	slog.InfoContext(
		ctx,
		"auth.token.revoked",
		slog.String("token_id", tokenID.String()),
		slog.String("user_id", revocation.Holder.ID.String()),
	)

	return revocation, nil
}

// lookupAuthToken resolves a token id to the token, its user, and its org,
// which is everything a revocation and its dry run report. The holder is read
// whether or not the account is active, because a deactivated user's token
// still authenticates and revoking it is the point.
func lookupAuthToken(
	ctx context.Context,
	repos *accounts.Repositories,
	tokenID uuid.UUID,
) (AuthTokenRevocation, error) {
	stored, err := repos.Tokens.GetByID(ctx, tokenID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokenRevocation{}, fmt.Errorf("no token %s exists: %w", tokenID, err)
		}

		slog.ErrorContext(
			ctx,
			"auth.token.lookup_failed",
			slog.String("token_id", tokenID.String()),
			slog.String("err", err.Error()),
		)

		return AuthTokenRevocation{}, fmt.Errorf("find token %s: %w", tokenID, err)
	}

	holder, err := repos.Users.GetByIDIncludingInactive(ctx, stored.UserID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"auth.token.holder_lookup_failed",
			slog.String("user_id", stored.UserID.String()),
			slog.String("err", err.Error()),
		)

		return AuthTokenRevocation{}, fmt.Errorf(
			"find the user assigned token %s: %w",
			tokenID,
			err,
		)
	}

	orgID, err := authTokenOrg(ctx, repos.Members, holder.ID)
	if err != nil {
		return AuthTokenRevocation{}, err
	}

	return AuthTokenRevocation{Token: stored, Holder: holder, OrgID: orgID}, nil
}

func runAuthTokenRevoke(
	ctx context.Context,
	factory *cli.Factory,
	input authTokenRevokeInput,
	sink clispec.ResultSink,
	execute bool,
) error {
	// Do not echo input.TokenID. An operator may paste a raw bearer instead
	// of an ID. Logging it would expose the bearer in logs and audit errors.
	tokenID, err := uuid.Parse(input.TokenID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"auth.token.id_invalid",
			slog.String("err", "--id is not a token id"),
		)

		return errInvalidAuthTokenID
	}

	repos, err := authTokenRepositories(ctx, factory)
	if err != nil {
		return err
	}
	defer repos.Close()
	var revocation AuthTokenRevocation
	if execute {
		revocation, err = RevokeAuthToken(ctx, repos, tokenID)
		if err != nil {
			return err
		}
	} else {
		revocation, err = lookupAuthToken(ctx, repos, tokenID)
		if err != nil {
			return err
		}
	}

	return writeAuthTokenResult(
		ctx,
		sink,
		authTokenRevokeResult{
			ResultMarker: clispec.ResultMarker{},
			Command:      "ops.auth.token-revoke",
			DryRun:       !execute,
			TokenID:      revocation.Token.ID.String(),
			UserID:       revocation.Holder.ID.String(),
			Email:        revocation.Holder.Email,
			Label:        revocation.Token.Label,
			OrgID:        revocation.OrgID.String(),
		},
	)
}
