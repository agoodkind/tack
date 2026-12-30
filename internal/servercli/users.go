package servercli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/adapters/accounts"
)

func ensureSeedUser(
	ctx context.Context,
	cfg *config.Config,
	userRepo accounts.UserRepository,
) (*user.User, error) {
	log := telemetry.L(ctx)
	existing, err := userRepo.GetByEmail(ctx, cfg.SeedEmail)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		slog.ErrorContext(ctx, "seed.get_user_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("get seed user: %w", err)
	}

	if existing != nil {
		log.InfoContext(ctx, "seed.user_exists", "id", existing.ID, "email", existing.Email)

		return existing, nil
	}

	created, err := userRepo.Create(
		ctx,
		&user.User{
			ID:          userIDForEmail(cfg.SeedEmail),
			Email:       cfg.SeedEmail,
			DisplayName: cfg.SeedName,
			AvatarURL:   nil,
			CreatedAt:   time.Time{},
			UpdatedAt:   time.Time{},
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "seed.create_user_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("create seed user: %w", err)
	}

	log.InfoContext(ctx, "seed.user_created", "id", created.ID, "email", created.Email)

	return created, nil
}
