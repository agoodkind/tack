package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/accounts"
	"goodkind.io/tack/internal/domain"
)

// failIssue reconciles an insert error that may follow a commit by calling
// RevokeAuthToken for tokenID on a context detached with
// [context.WithoutCancel]. Successful revocation confirms deletion;
// domain.ErrNotFound confirms that the token does not exist. Other errors leave
// its state unknown and direct the operator to token-list.
func failIssue(
	ctx context.Context,
	repos *accounts.Repositories,
	tokenID uuid.UUID,
	cause error,
) error {
	reconcileCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), authTokenRecordTimeout)
	defer cancel()
	_, revokeErr := RevokeAuthToken(reconcileCtx, repos, tokenID)
	switch {
	case revokeErr == nil:
		slog.WarnContext(
			ctx,
			"auth.token.create_committed_despite_error",
			slog.String("token_id", tokenID.String()),
		)

		return fmt.Errorf(
			"issue token %s: creation returned an error; cleanup revoked the token: %w",
			tokenID,
			cause,
		)
	case errors.Is(revokeErr, domain.ErrNotFound):
		return cause
	default:
		slog.ErrorContext(
			ctx,
			"auth.token.create_unverified",
			slog.String("token_id", tokenID.String()),
			slog.String("err", revokeErr.Error()),
		)

		return fmt.Errorf(
			"issue token %s: revocation failed; check token-list and revoke it by ID if present: %w",
			tokenID,
			errors.Join(cause, revokeErr),
		)
	}
}

// withdrawUnconfirmedToken revokes tokenID through RevokeAuthToken when the
// command cannot report the bearer value. It uses [context.WithoutCancel] with
// a timeout and includes tokenID in any error from revocation.
func withdrawUnconfirmedToken(
	ctx context.Context,
	repos *accounts.Repositories,
	tokenID uuid.UUID,
	cause error,
) error {
	withdrawCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), authTokenRecordTimeout)
	defer cancel()
	if _, revokeErr := RevokeAuthToken(withdrawCtx, repos, tokenID); revokeErr != nil {
		slog.ErrorContext(
			ctx,
			"auth.token.unconfirmed_token_remains",
			slog.String("token_id", tokenID.String()),
			slog.String("err", revokeErr.Error()),
		)

		return fmt.Errorf(
			"token %s was issued and could not be withdrawn; revoke it by id: %w",
			tokenID,
			errors.Join(cause, revokeErr),
		)
	}

	slog.WarnContext(ctx, "auth.token.withdrawn", slog.String("token_id", tokenID.String()))

	return fmt.Errorf("token %s withdrawn: %w", tokenID, cause)
}
