package command

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"goodkind.io/tack/adapters/tidb/accounts"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/core/telemetry"
)

func seedToken(
	ctx context.Context,
	cfg *config.Config,
	tokenRepo accounts.TokenRepository,
	seededUser *user.User,
	orgID uuid.UUID,
) error {
	log := telemetry.L(ctx)
	if cfg.SeedAPIToken == "" {
		log.InfoContext(ctx, "seed.token_skipped")

		return nil
	}

	_, err := tokenRepo.Create(ctx, orgID, seededUser.ID, cfg.SeedAPIToken, "seed")
	switch {
	case errors.Is(err, domain.ErrAlreadyExists):
		log.InfoContext(ctx, "seed.prod_token_exists")
	case err != nil:
		slog.ErrorContext(ctx, "seed.create_token_failed", slog.String("err", err.Error()))

		return fmt.Errorf("seed: create token: %w", err)
	}

	return nil
}
