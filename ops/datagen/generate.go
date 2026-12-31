package datagen

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

// Summary reports the completed generator work.
type Summary struct {
	Scale             string
	Seed              int64
	DryRun            bool
	ToolCalls         int64
	Created           int
	Reused            int
	Workspaces        int
	Projects          int
	Issues            int
	ManifestRequestID string    `exhaustruct:"optional"`
	ManifestOrgID     uuid.UUID `exhaustruct:"optional"`
}

// Generator builds the QA corpus through one Driver.
type Generator struct {
	driver         *Driver
	content        *Content
	identities     Identities
	scale          Scale
	seed           int64
	dryRun         bool
	productionAuth bool
	redactAuditPII bool
	redactActor    ActorRedactor
	// probeNodeID stores the first generated node's raw ID for the
	// cross-org isolation probe.
	probeNodeID string
	summary     Summary
}

// GeneratorOptions controls environment-dependent corpus probes. RedactActor
// runs host redaction for the optional PII probe. A nil RedactActor skips that
// probe when reader and redactor DSNs are unavailable.
type GeneratorOptions struct {
	DryRun         bool
	ProductionAuth bool
	RedactAuditPII bool
	RedactActor    ActorRedactor `exhaustruct:"optional"`
}

// NewGenerator constructs a deterministic corpus generator.
//
// A seed and scale determine which tenants the generator prepares.
//
//	Scale: "small"
func NewGenerator(
	driver *Driver,
	content *Content,
	identities Identities,
	scale Scale,
	seed int64,
	options GeneratorOptions,
) *Generator {
	generator := &Generator{
		driver:         driver,
		content:        content,
		identities:     identities,
		scale:          scale,
		seed:           seed,
		dryRun:         options.DryRun,
		productionAuth: options.ProductionAuth,
		redactAuditPII: options.RedactAuditPII,
		redactActor:    options.RedactActor,
		summary: Summary{
			Scale:      scale.Name,
			Seed:       seed,
			DryRun:     options.DryRun,
			Workspaces: len(identities.Workspaces),
		},
	}
	registerIdentityTokens(driver, identities)
	return generator
}

func registerIdentityTokens(driver *Driver, identities Identities) {
	driver.registerTokenIdentity(identities.ExpiredToken, identities.ExpiredRequestToken)
	driver.registerTokenIdentity(identities.BogusToken, identities.BogusRequestToken)
	for _, workspace := range identities.Workspaces {
		for _, actor := range workspace.Actors {
			driver.registerTokenIdentity(actor.Token, actor.RequestToken)
		}
	}
}

// Run generates all requested tenants and exercises negative
// authentication.
//
// The generator checks that the server rejects invalid credentials
// alongside requests from valid actors.
//
//	401 Unauthorized
func (g *Generator) Run(ctx context.Context) (Summary, error) {
	// Read orientation before tool calls, including rejected-token probes,
	// to follow the resource's required session order.
	if err := g.readGettingStartedResource(ctx); err != nil {
		return Summary{}, err
	}
	if err := g.exerciseRejectedTokens(ctx); err != nil {
		return Summary{}, err
	}
	if err := g.exerciseHTTPRoutes(ctx); err != nil {
		return Summary{}, err
	}
	for workspaceIndex, workspace := range g.identities.Workspaces {
		if err := g.generateWorkspace(ctx, workspaceIndex, workspace); err != nil {
			return Summary{}, err
		}
	}
	if err := g.probeCrossOrgIsolation(ctx); err != nil {
		return Summary{}, err
	}
	cascade, err := g.VerifyCascadeDelete(ctx)
	if err != nil {
		return Summary{}, err
	}
	slog.InfoContext(ctx, "qa.datagen.cascade_completed", slog.Any("deletes", cascade.Deletes))
	if err := g.redactOneActor(ctx); err != nil {
		return Summary{}, err
	}
	g.summary.ToolCalls = g.driver.CallCount()
	return g.summary, nil
}
