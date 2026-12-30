package datagen

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

func (g *Generator) exerciseRejectedTokens(ctx context.Context) error {
	if !g.productionAuth {
		slog.InfoContext(
			ctx,
			"qa.datagen.auth_probes_skipped",
			slog.String("reason", "development auth does not validate SQL tokens"),
		)
		return nil
	}
	probes := []authProbe{
		{label: "expired", token: g.identities.ExpiredToken},
		{label: "bogus", token: g.identities.BogusToken},
	}
	slices.SortFunc(
		probes,
		func(left, right authProbe) int {
			return strings.Compare(left.label, right.label)
		},
	)
	for _, probe := range probes {
		_, err := g.driver.Call(
			ctx,
			probe.token,
			"tack_list_workspaces",
			ToolArguments{},
		)
		if g.dryRun {
			continue
		}
		if err == nil {
			return fmt.Errorf("qa datagen: %s token was unexpectedly accepted", probe.label)
		}
		if !isAuthenticationRejection(err) {
			return loggedError(
				ctx,
				fmt.Sprintf("qa datagen: %s token probe expected HTTP 401", probe.label),
				err,
			)
		}
	}
	return nil
}

type authProbe struct {
	label string
	token string
}

// readGettingStartedResource reads the MCP orientation resource as the first
// workspace's first actor and exercises mcp.resource_read recording (TACK-340).
func (g *Generator) readGettingStartedResource(ctx context.Context) error {
	if len(g.identities.Workspaces) == 0 || len(g.identities.Workspaces[0].Actors) == 0 {
		slog.InfoContext(
			ctx,
			"qa.datagen.resource_read_skipped",
			slog.String("reason", "the scale does not generate an actor for the resource read"),
		)
		return nil
	}
	actor := g.identities.Workspaces[0].Actors[0]
	if _, err := g.driver.ReadResource(ctx, actor.Token, gettingStartedURI); err != nil {
		return loggedError(ctx, "qa datagen: read "+gettingStartedURI, err)
	}
	return nil
}

func (g *Generator) now() time.Time {
	return g.content.ReferenceTime()
}
