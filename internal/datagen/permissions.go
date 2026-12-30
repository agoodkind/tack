package datagen

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/config"
)

const (
	// Both organizations store accessPhrase. Authorization is the only
	// difference between their results.
	accessPhrase = "umber lantern access ledger"
	// accessCallerNodes exceeds one public page of 25 nodes. The first page
	// of the caller organization returns a continuation cursor.
	accessCallerNodes  = 30
	accessForeignNodes = 3
	// foreignSeedOffset derives the foreign organization from the
	// verification seed.
	foreignSeedOffset = 1
	// revokedActorIndex selects the actor that the revocation check removes
	// from the organization. Actor 0 runs every other check.
	revokedActorIndex = 2
)

// verifyAccess checks result organizations against resolve records and requires
// tack_search to enforce current membership. It creates matching text in a
// second organization, checks refusal under each foreign entry, replays a
// cursor, and checks refusal after membership removal.
func (r searchRun) verifyAccess(
	ctx context.Context,
	cfg *config.Config,
	seed int64,
	workspace WorkspaceIdentity,
) error {
	if len(workspace.Actors) <= revokedActorIndex {
		return fmt.Errorf(
			"qa datagen: workspace %s has %d actors, want more than %d",
			workspace.Slug,
			len(workspace.Actors),
			revokedActorIndex,
		)
	}
	scale, err := ParseScale(searchVerificationScale)
	if err != nil {
		return err
	}
	foreign, err := BootstrapIdentities(ctx, cfg, seed+foreignSeedOffset, scale)
	if err != nil {
		return err
	}
	foreignWorkspace := foreign.Workspaces[0]
	foreignFixture, err := newSearchFixture(
		ctx,
		r.fixture.stores,
		r.fixture.members,
		foreignWorkspace,
	)
	if err != nil {
		return err
	}
	// Both runs record titles and IDs in one registry for the organization checks.
	foreignFixture.titles = r.fixture.titles
	foreignEntry, err := r.fixture.stores.Views.Get(ctx, foreignFixture.entryID)
	if err != nil || foreignEntry == nil {
		return loggedError(
			ctx,
			"qa datagen: read foreign entry node "+foreignFixture.entryID.String(),
			errMissing(err),
		)
	}
	foreignFixture.titles.Add(
		SearchItem{Title: foreignWorkspace.Slug, NodeType: foreignEntry.NodeType},
		foreignFixture.entryID,
	)
	callerNodes, err := putAccessNodes(ctx, r.fixture, "caller access case ", accessCallerNodes)
	if err != nil {
		return err
	}
	foreignNodes, err := putAccessNodes(
		ctx,
		foreignFixture,
		"foreign access case ",
		accessForeignNodes,
	)
	if err != nil {
		return err
	}
	foreignRun := r
	foreignRun.token, foreignRun.entry, foreignRun.fixture = foreignWorkspace.Actors[0].Token, foreignWorkspace.Slug, foreignFixture
	checks := []struct {
		description string
		check       func(context.Context) error
	}{
		{
			"isolate caller results",
			func(ctx context.Context) error { return r.isolated(ctx, callerNodes, foreignNodes) },
		},
		{
			"isolate foreign results",
			func(ctx context.Context) error {
				return foreignRun.isolated(ctx, foreignNodes, callerNodes)
			},
		},
	}
	for _, step := range checks {
		if err := r.eventually(ctx, step.description, step.check); err != nil {
			return err
		}
	}
	if err := r.refused(ctx, foreignRun.token, r.entry, ""); err != nil {
		return loggedError(ctx, "qa datagen: refuse foreign actor", err)
	}
	if err := r.refused(ctx, r.token, foreignRun.entry, ""); err != nil {
		return loggedError(ctx, "qa datagen: refuse caller under foreign entry", err)
	}
	if err := r.verifyReplay(ctx); err != nil {
		return err
	}
	if err := r.verifyRevocation(ctx, cfg, workspace); err != nil {
		return err
	}
	slog.InfoContext(
		ctx,
		"qa.datagen.search_access_verified",
		slog.String("workspace", workspace.Slug),
		slog.String("foreign_workspace", foreignWorkspace.Slug),
		slog.Int("caller_nodes", len(callerNodes)),
		slog.Int("foreign_nodes", len(foreignNodes)),
	)
	return nil
}
