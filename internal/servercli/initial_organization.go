package servercli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/service"
)

// ensureSeedOrg returns the org that the node_by_property index of knownOrgID
// lists for the seed slug, or the ID of a new org. It seeds the org's node
// types and property definitions with SeedOrg before it creates a new org
// node. After strict validation activates, CreateAtomic validates the org node
// against the node type org of that org and refuses it when the type does not
// exist.
func ensureSeedOrg(
	ctx context.Context,
	stores *fdbadapter.Stores,
	seeder *service.Seeder,
	cfg *config.Config,
	knownOrgID uuid.UUID,
) (uuid.UUID, error) {
	existing, err := findSeedNode(ctx, stores, "org", cfg.SeedOrgSlug, knownOrgID)
	if err != nil {
		return uuid.Nil, err
	}

	orgID := existing
	if orgID == uuid.Nil {
		orgID = seedNodeID("org", cfg.SeedOrgSlug, uuid.Nil)
	}

	if err := seeder.SeedOrg(ctx, orgID); err != nil {
		slog.ErrorContext(ctx, "seed.org_definitions_failed", slog.String("err", err.Error()))

		return uuid.Nil, fmt.Errorf("seed: seed org definitions: %w", err)
	}

	if existing != uuid.Nil {
		return existing, nil
	}

	if err := createSeedNode(
		ctx,
		stores,
		orgID,
		"org",
		cfg.SeedOrgSlug,
		cfg.SeedOrgName,
		uuid.Nil,
	); err != nil {
		return uuid.Nil, err
	}

	return orgID, nil
}
