package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"goodkind.io/tack/internal/adapters/accounts"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// authTokenRepositories opens the auth database using DATABASE_URL. Token commands
// require only SQL access, including in the host-networked ops container,
// which cannot connect to FoundationDB.
func authTokenRepositories(
	ctx context.Context,
	factory *cli.Factory,
) (*accounts.Repositories, error) {
	repos, err := accounts.Open(ctx, factory.Cfg)
	if err != nil {
		slog.ErrorContext(ctx, "auth.token.pool_failed", slog.String("err", err.Error()))
		return nil, fmt.Errorf("open the auth database for the token command: %w", err)
	}

	return repos, nil
}

func writeAuthTokenResult(
	ctx context.Context,
	sink clispec.ResultSink,
	result clispec.Result,
) error {
	if err := clispec.WriteJSONValue(ctx, sink, result); err != nil {
		slog.ErrorContext(ctx, "auth.token.report_failed", slog.String("err", err.Error()))
		return fmt.Errorf("write the token command report: %w", err)
	}

	return nil
}

func runAuthTokenCreate(
	ctx context.Context,
	factory *cli.Factory,
	input authTokenCreateInput,
	sink clispec.ResultSink,
	execute bool,
) error {
	repos, err := authTokenRepositories(ctx, factory)
	if err != nil {
		return err
	}
	defer repos.Close()
	result := authTokenCreateResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "ops.auth.token-create",
		DryRun:       !execute,
		UserID:       "",
		Email:        "",
		Label:        strings.TrimSpace(input.Label),
		OrgID:        "",
		TokenID:      "",
		CreatedAt:    "",
		Token:        "",
	}
	if !execute {
		// Dry runs apply the same input validation as execution.
		if result.Label == "" {
			return errTokenLabelRequired
		}

		holder, err := authTokenHolder(ctx, repos, input.Email, false)
		if err != nil {
			return err
		}

		orgID, err := authTokenOrg(ctx, repos.Members, holder.ID)
		if err != nil {
			return err
		}

		result.UserID, result.Email, result.OrgID = holder.ID.String(), holder.Email, orgID.String()

		return writeAuthTokenResult(ctx, sink, result)
	}

	issue, err := IssueAuthToken(ctx, repos, input.Email, input.Label)
	if err != nil {
		return err
	}

	result.UserID, result.Email, result.OrgID = issue.Holder.ID.String(), issue.Holder.Email, issue.OrgID.String()
	result.TokenID, result.CreatedAt = issue.Token.ID.String(), issue.Token.CreatedAt.UTC().Format(
		time.RFC3339,
	)
	result.Label, result.Token = issue.Token.Label, issue.Raw
	if writeErr := writeAuthTokenResult(ctx, sink, result); writeErr != nil {
		// The command prints the raw value once and does not store it.
		// Revoke the credential with an audit record if reporting fails.
		return withdrawUnconfirmedToken(
			ctx,
			repos,
			issue.Token.ID,
			fmt.Errorf("the token value could not be reported: %w", writeErr),
		)
	}

	return nil
}

func runAuthTokenList(
	ctx context.Context,
	factory *cli.Factory,
	input authTokenListInput,
	sink clispec.ResultSink,
) error {
	repos, err := authTokenRepositories(ctx, factory)
	if err != nil {
		return err
	}
	defer repos.Close()
	holder, err := authTokenHolder(ctx, repos, input.Email, true)
	if err != nil {
		return err
	}

	tokens, err := repos.Tokens.List(ctx, holder.ID)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"auth.token.list_failed",
			slog.String("user_id", holder.ID.String()),
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("list tokens for %s: %w", holder.Email, err)
	}

	entries := make([]authTokenListEntry, 0, len(tokens))
	for _, stored := range tokens {
		entry := authTokenListEntry{
			TokenID:   stored.ID.String(),
			Label:     stored.Label,
			CreatedAt: stored.CreatedAt.UTC().Format(time.RFC3339),
			LastUsed:  "",
			ExpiresAt: "",
		}
		if stored.LastUsed != nil {
			entry.LastUsed = stored.LastUsed.UTC().Format(time.RFC3339)
		}

		if stored.ExpiresAt != nil {
			entry.ExpiresAt = stored.ExpiresAt.UTC().Format(time.RFC3339)
		}

		entries = append(entries, entry)
	}

	return writeAuthTokenResult(
		ctx,
		sink,
		authTokenListResult{
			ResultMarker: clispec.ResultMarker{},
			Command:      "ops.auth.token-list",
			UserID:       holder.ID.String(),
			Email:        holder.Email,
			Tokens:       entries,
		},
	)
}
