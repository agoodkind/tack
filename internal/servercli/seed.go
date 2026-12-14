package servercli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"goodkind.io/tack/internal/adapters/accounts"
	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/adapters/postgres/migration"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/service"
	"goodkind.io/tack/internal/telemetry"
	"goodkind.io/tack/migrations"
)

var (
	errSeedIdentityRequired = errors.New("seed: SEED_EMAIL and SEED_NAME are both required")
	errSeedOrgExists        = errors.New(
		"seed refused: database already contains at least one org; " +
			"pass --allow-reseed to override (TACK-230, 2026-05-09 parallel-org outage)",
	)
)

type seedInput struct {
	clispec.InputMarker

	AllowReseed bool
}

// seedOp seeds the initial user, org, workspace, and API token. It refuses to
// run against a non-empty database unless the caller supplies --allow-reseed.
func seedOp(factory *cli.Factory) clispec.Operation[seedInput] {
	return clispec.Operation[seedInput]{
		Group:    nil,
		Aliases:  nil,
		Hidden:   false,
		Long:     "",
		Examples: nil,
		Args:     nil,
		DryRun:   nil,

		Name: clispec.Name{
			CLIOverride: "",
			Canonical:   "seed",
		},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,

			Verb:    string(audit.VerbBootstrapSeed),
			Mutates: true,
		},
		Short: "Seed the initial user, org, workspace, and API token",
		Params: []clispec.Param[seedInput]{
			clispec.BoolParam(
				"allow-reseed",
				"Allow seed against a non-empty database; required for re-seeding production",
				false,
				func(in *seedInput, v bool) { in.AllowReseed = v },
			),
		},
		New: func() seedInput {
			return seedInput{
				InputMarker: clispec.InputMarker{},
				AllowReseed: false,
			}
		},
		Run: func(ctx context.Context, input seedInput, sink clispec.ResultSink) error {
			nonEmpty, err := orgsExist(ctx, factory.Cfg)
			if err != nil {
				return err
			}

			if nonEmpty && !input.AllowReseed {
				return errSeedOrgExists
			}

			if factory.Cfg.SeedEmail == "" || factory.Cfg.SeedName == "" {
				return errSeedIdentityRequired
			}

			if err := execSeed(ctx, factory.Cfg); err != nil {
				return err
			}

			return sink.WriteText(ctx, "seed complete")
		},
	}
}

// execSeed creates the initial user, org, and workspace using the generic Node
// primitives. This is the one place in the system that references specific
// NodeType names (via service.Seeder constants). It returns any fatal error to
// the caller rather than exiting in place.
func execSeed(ctx context.Context, cfg *config.Config) error {
	ctx, span := telemetry.StartSpan(ctx, "seed.run", trace.WithSpanKind(trace.SpanKindInternal))
	defer span.End()
	ctx = telemetry.WithTraceLogger(ctx, slog.String("command", "seed"))
	log := telemetry.L(ctx)

	if cfg.SQLBackend != config.SQLBackendTiDB {
		if err := migration.Migrate(ctx, cfg.DatabaseURL, migrations.FS); err != nil {
			slog.ErrorContext(ctx, "seed.migrate_failed", slog.String("err", err.Error()))

			return fmt.Errorf("seed: migrate: %w", err)
		}
	}

	accountRepos, err := accounts.Open(ctx, cfg)
	if err != nil {
		return fmt.Errorf("open seed account repositories: %w", err)
	}
	defer accountRepos.Close()

	fdbStores, err := fdbadapter.NewStores(cfg.FDBClusterFile, cfg.FDBTransactionTimeout, nil)
	if err != nil {
		slog.ErrorContext(ctx, "seed.foundationdb_failed", slog.String("err", err.Error()))

		return fmt.Errorf("seed: foundationdb: %w", err)
	}

	if cfg.SearchEndpoint != "" {
		fdbStores.EnableSearchWork()
	}

	seeder := service.NewSeeder(fdbStores.PropertyDefs, fdbStores.NodeTypes)

	seededUser, err := ensureSeedUser(ctx, cfg, accountRepos.Users)
	if err != nil {
		return err
	}

	existingOrgIDs, memberErr := accountRepos.Members.ListOrgIDsForUser(ctx, seededUser.ID)
	if memberErr != nil {
		log.WarnContext(ctx, "seed.list_memberships_failed", "err", memberErr)
	}

	var knownOrgID uuid.UUID
	if len(existingOrgIDs) > 0 {
		knownOrgID = existingOrgIDs[0]
	}

	orgID, err := ensureSeedOrg(ctx, fdbStores, seeder, cfg, knownOrgID)
	if err != nil {
		return err
	}

	if err := seedMembership(ctx, accountRepos.Members, orgID, seededUser.ID); err != nil {
		return err
	}

	// orgID specifies both the workspace's parent and its lookup organization.
	wsID, err := ensureNode(
		ctx,
		fdbStores,
		"workspace",
		cfg.SeedWorkspaceSlug,
		cfg.SeedWorkspaceName,
		orgID,
		orgID,
	)
	if err != nil {
		return err
	}

	// Production authentication looks up the bearer's SHA-256 hash in api_tokens.
	// ENV=development uses the raw user UUID without a token lookup.
	// Print both credentials for selecting the one the environment requires.
	if err := seedToken(ctx, cfg, accountRepos.Tokens, seededUser, orgID); err != nil {
		return err
	}

	log.InfoContext(
		ctx,
		"seed.completed",
		"user_id",
		seededUser.ID,
		"org_id",
		orgID,
		"workspace_id",
		wsID,
	)

	return nil
}
