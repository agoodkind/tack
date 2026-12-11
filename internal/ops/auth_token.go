package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"goodkind.io/tack/internal/adapters/accounts"
	"goodkind.io/tack/internal/auth"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/token"
	"goodkind.io/tack/internal/domain/user"
)

var (
	errTokenEmailRequired = errors.New("an email is required to identify the token's user")
	errTokenLabelRequired = errors.New(
		"a label is required to identify the client that uses the token",
	)
)

// AuthTokenIssue is what one issue produced. Raw is the bearer value and
// exists only in this struct and in the operator's terminal.
type AuthTokenIssue struct {
	Token  *token.Token
	Holder *user.User
	OrgID  uuid.UUID
	Raw    string
}

// authTokenHolder finds a user by email with the case-sensitive comparison
// the users table uses. Token issuance requires an active user. Listing also
// includes inactive users to permit revoking tokens that still authenticate.
// The seed command creates users.
func authTokenHolder(
	ctx context.Context,
	repos *accounts.Repositories,
	email string,
	includeInactive bool,
) (*user.User, error) {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return nil, errTokenEmailRequired
	}

	users := repos.Users
	var holder *user.User
	var err error
	if includeInactive {
		holder, err = users.GetByEmailIncludingInactive(ctx, trimmed)
	} else {
		holder, err = users.GetByEmail(ctx, trimmed)
	}

	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		slog.ErrorContext(
			ctx,
			"auth.token.user_lookup_failed",
			slog.String("email", trimmed),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("find user %q: %w", trimmed, err)
	}

	if holder == nil || errors.Is(err, domain.ErrNotFound) {
		return nil, tokenUserMissingError{Email: trimmed, IncludeInactive: includeInactive}
	}

	return holder, nil
}

// IssueAuthToken creates a token for an active user and returns its bearer
// value.
//
// TokenRepo.CreateWithID assigns the supplied UUIDv7 and records the audit
// operation from ctx. The database stores the bearer hash; Raw contains the
// bearer value for the command to display once.
//
// For alex@example.test and the label " CI ":
//   - An active account with an organization receives a token labeled "CI".
//   - An inactive account cannot receive a new token.
func IssueAuthToken(
	ctx context.Context,
	repos *accounts.Repositories,
	email string,
	label string,
) (AuthTokenIssue, error) {
	trimmedLabel := strings.TrimSpace(label)
	if trimmedLabel == "" {
		return AuthTokenIssue{}, errTokenLabelRequired
	}

	holder, err := authTokenHolder(ctx, repos, email, false)
	if err != nil {
		return AuthTokenIssue{}, err
	}

	orgID, err := authTokenOrg(ctx, repos.Members, holder.ID)
	if err != nil {
		return AuthTokenIssue{}, err
	}

	raw, err := auth.NewBearerToken()
	if err != nil {
		slog.ErrorContext(ctx, "auth.token.generate_failed", slog.String("err", err.Error()))

		return AuthTokenIssue{}, fmt.Errorf("issue token for %s: %w", holder.Email, err)
	}

	tokenID := uuid.Must(uuid.NewV7())
	issued, err := repos.Tokens.CreateWithID(ctx, orgID, tokenID, holder.ID, raw, trimmedLabel)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"auth.token.create_failed",
			slog.String("token_id", tokenID.String()),
			slog.String("user_id", holder.ID.String()),
			slog.String("err", err.Error()),
		)

		return AuthTokenIssue{}, failIssue(
			ctx,
			repos,
			tokenID,
			fmt.Errorf("issue token %s for %s: %w", tokenID, holder.Email, err),
		)
	}

	slog.InfoContext(
		ctx,
		"auth.token.issued",
		slog.String("token_id", issued.ID.String()),
		slog.String("user_id", holder.ID.String()),
		slog.String("label", issued.Label),
	)

	return AuthTokenIssue{Token: issued, Holder: holder, OrgID: orgID, Raw: raw}, nil
}

type tokenUserMissingError struct {
	Email           string
	IncludeInactive bool
}

func (failure tokenUserMissingError) Error() string {
	if failure.IncludeInactive {
		return fmt.Sprintf("no user %q exists", failure.Email)
	}

	return fmt.Sprintf(
		"no active user %q exists; token issuance requires an existing user",
		failure.Email,
	)
}
