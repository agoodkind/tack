package datagen

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
)

const (
	twoProcessEndpointCount = 2
	twoProcessNodeCount     = 80
	twoProcessNamePrefix    = "two process case "
)

// VerifySearchTwoProcess resolves search results to node IDs and checks
// continuation, replay, and membership revocation across two remote Tack
// processes in an isolated organization.
//
// The probe checks that a second process honors a membership change after
// the first process opens a session.
//
//	["https://qa-a.example.invalid", "https://qa-b.example.invalid"]
func VerifySearchTwoProcess(
	ctx context.Context,
	cfg *config.Config,
	endpoints []string,
	client *http.Client,
) error {
	if len(endpoints) != twoProcessEndpointCount {
		return loggedError(
			ctx,
			"qa datagen: verify two-process search",
			fmt.Errorf("got %d endpoints, want %d", len(endpoints), twoProcessEndpointCount),
		)
	}
	if err := ValidateTarget(cfg); err != nil {
		return loggedError(ctx, "qa datagen: validate search target", err)
	}
	if !cfg.SearchPublicEnabled {
		return loggedError(ctx, "qa datagen: verify two-process search", errPublicSearchDisabled)
	}
	limits, err := config.LoadSearchQuerySettings(ctx)
	if err != nil {
		return loggedError(ctx, "qa datagen: load search settings", err)
	}
	scale, err := ParseScale(searchVerificationScale)
	if err != nil {
		return err
	}
	seed := clock.Now().UnixNano()
	drivers := make([]*Driver, 0, len(endpoints))
	for _, endpoint := range endpoints {
		driver, err := NewRemoteDriver(endpoint, client, seed)
		if err != nil {
			return loggedError(ctx, "qa datagen: build remote driver for "+endpoint, err)
		}
		drivers = append(drivers, driver)
	}
	identities, err := BootstrapIdentities(ctx, cfg, seed, scale)
	if err != nil {
		return err
	}
	stores, members, closeMembers, err := openSearchFixtureStores(ctx, cfg, "two-process search")
	if err != nil {
		return err
	}
	defer closeMembers()
	workspace := identities.Workspaces[0]
	if len(workspace.Actors) <= revokedActorIndex {
		return loggedError(
			ctx,
			"qa datagen: verify two-process search",
			fmt.Errorf("workspace %s has %d actors", workspace.Slug, len(workspace.Actors)),
		)
	}
	fixture, err := newSearchFixture(ctx, stores, members, workspace)
	if err != nil {
		return err
	}
	nodes, err := putAccessNodes(ctx, fixture, twoProcessNamePrefix, twoProcessNodeCount)
	if err != nil {
		return err
	}
	run := searchRun{
		driver: drivers[0],
		token:  workspace.Actors[0].Token,
		entry:  workspace.Slug,
		limits: searchLimits{
			MaxResults:       limits.MaxResults,
			MaxResponseBytes: limits.MaxResponseBytes,
		},
		fixture: fixture,
		phrases: searchPhrases{},
		pages:   nil,
	}
	indexed := func(ctx context.Context) error { return run.includes(ctx, accessPhrase, nodes...) }
	if err := run.eventually(ctx, "index two-process nodes", indexed); err != nil {
		return err
	}
	baseline, err := traverseSearch(
		ctx,
		drivers[0],
		run.identities(),
		run.token,
		run.entry,
		accessPhrase,
		run.limits,
	)
	if err != nil {
		return err
	}
	alternated, err := run.alternate(ctx, drivers)
	if err != nil {
		return err
	}
	if !slices.Equal(baseline, alternated) {
		return loggedError(
			ctx,
			"qa datagen: alternate search endpoints",
			fmt.Errorf("alternating traversal returned %v, want %v", alternated, baseline),
		)
	}
	if err := run.replayAcross(ctx, drivers); err != nil {
		return err
	}
	if err := run.revokeAcross(ctx, cfg, drivers, workspace); err != nil {
		return err
	}
	slog.InfoContext(
		ctx,
		"qa.datagen.search_two_process_verified",
		slog.String("workspace", workspace.Slug),
		slog.String("org_id", workspace.OrgID.String()),
		slog.Int64("seed", seed),
		slog.Int("nodes", len(baseline)),
	)
	return nil
}
