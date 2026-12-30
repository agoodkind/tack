package datagen

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/adapters/tidb"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/service"
)

// PlanIdentities returns deterministic request identities without writing
// them.
//
// Seed 42 gives the first organization this slug.
//
//	"qa-42-org-01"
func PlanIdentities(cfg *config.Config, seed int64, scale Scale) Identities {
	return plannedIdentities(cfg, seed, scale)
}

// BootstrapIdentities creates the SQL identities and FDB entry points.
//
// Each workspace connects its actors to the organization that owns it.
//
//	WorkspaceIdentity{OrgSlug: "qa-42-org-01"}
func BootstrapIdentities(
	ctx context.Context,
	cfg *config.Config,
	seed int64,
	scale Scale,
) (Identities, error) {
	identities := plannedIdentities(cfg, seed, scale)
	if err := mintTokens(&identities, cfg); err != nil {
		return Identities{}, err
	}
	pool, err := tidb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return Identities{}, loggedError(ctx, "qa datagen: open tidb", err)
	}
	defer func() { _ = pool.Close() }()
	stores, err := fdbadapter.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout)
	if err != nil {
		return Identities{}, loggedError(ctx, "qa datagen: open foundationdb", err)
	}
	if cfg.SearchEndpoint != "" {
		stores.EnableSearchWork()
	}
	users := tidb.NewUserRepo(pool)
	tokens := tidb.NewTokenRepo(pool)
	members := tidb.NewOrgMemberRepo(pool)
	seededOrgs := make(map[string]struct{})
	for workspaceIndex := range identities.Workspaces {
		workspace := &identities.Workspaces[workspaceIndex]
		if _, ok := seededOrgs[workspace.OrgID.String()]; !ok {
			if err := service.NewSeeder(stores.PropertyDefs, stores.NodeTypes).SeedOrg(
				ctx,
				workspace.OrgID,
			); err != nil {
				return Identities{}, loggedError(ctx, "qa datagen: seed org", err)
			}
			if err := seedQAPropertyDefs(ctx, stores.PropertyDefs, workspace.OrgID); err != nil {
				return Identities{}, err
			}
			if err := bootstrapOrg(ctx, stores, workspace); err != nil {
				return Identities{}, err
			}
			if err := bootstrapActors(ctx, users, tokens, members, workspace); err != nil {
				return Identities{}, err
			}
			seededOrgs[workspace.OrgID.String()] = struct{}{}
		}
		if err := bootstrapWorkspace(ctx, stores, workspace); err != nil {
			return Identities{}, err
		}
	}
	if err := expireToken(
		ctx,
		tokens,
		identities.ExpiredToken,
		identities.Workspaces[0],
	); err != nil {
		return Identities{}, err
	}
	return identities, nil
}

func mintTokens(identities *Identities, cfg *config.Config) error {
	rawTokens := make(map[uuid.UUID]string)
	for workspaceIndex := range identities.Workspaces {
		workspace := &identities.Workspaces[workspaceIndex]
		for actorIndex := range workspace.Actors {
			actor := &workspace.Actors[actorIndex]
			rawToken, ok := rawTokens[actor.UserID]
			if !ok {
				var err error
				rawToken, err = tokenFor()
				if err != nil {
					slog.Error(
						"qa.datagen.token_generation_failed",
						slog.String("err", err.Error()),
					)
					return fmt.Errorf("qa datagen: generate token: %w", err)
				}
				rawTokens[actor.UserID] = rawToken
			}
			actor.RawToken = rawToken
			if cfg.Env != "development" {
				actor.Token = rawToken
			}
		}
	}
	var err error
	identities.ExpiredToken, err = tokenFor()
	if err != nil {
		slog.Error("qa.datagen.expired_token_generation_failed", slog.String("err", err.Error()))
		return fmt.Errorf("qa datagen: generate expired token: %w", err)
	}
	identities.BogusToken, err = tokenFor()
	if err != nil {
		slog.Error("qa.datagen.bogus_token_generation_failed", slog.String("err", err.Error()))
		return fmt.Errorf("qa datagen: generate bogus token: %w", err)
	}
	return nil
}
