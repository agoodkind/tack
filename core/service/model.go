package service

import (
	"context"
	"errors"
	"log/slog"

	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// SearchModelRepairPorts are the engine, the repair record store, and the
// serving index reader of the model repair.
type SearchModelRepairPorts struct {
	Engine  searchdomain.ModelRepairEngine
	Records searchdomain.ModelRepairStore
	Index   searchdomain.ServingIndexReader
}

// SearchModelRepair deploys the serving model again when ML Commons leaves
// it PARTIALLY_DEPLOYED or DEPLOY_FAILED with no deploy task running. Native
// automatic redeploy stays enabled. The repair acts only after the stuck
// state is StuckAfter old, at most MaxAttempts times per stuck episode, and
// only while public search is enabled.
type SearchModelRepair struct {
	ports    SearchModelRepairPorts
	clock    clock.Clock
	settings config.SearchModelRepairSettings
	gates    SearchModelRepairGates
}

// SearchModelRepairGates are the process switches of the repair. Enabled is
// OPENSEARCH_MODEL_REPAIR_ENABLED, and PublicSearch is
// OPENSEARCH_PUBLIC_ENABLED.
type SearchModelRepairGates struct {
	Enabled      bool
	PublicSearch bool
}

// NewSearchModelRepair constructs the model repair check.
//
// The check uses the supplied repair settings.
//
//	MaxAttempts: 3
func NewSearchModelRepair(
	ports SearchModelRepairPorts,
	source clock.Clock,
	settings config.SearchModelRepairSettings,
	gates SearchModelRepairGates,
) *SearchModelRepair {
	return &SearchModelRepair{ports: ports, clock: source, settings: settings, gates: gates}
}

// Settings returns the repair settings.
//
// The result includes the interval between checks.
//
//	CheckInterval: 15s
func (r *SearchModelRepair) Settings() config.SearchModelRepairSettings { return r.settings }

// Enabled reports whether the process enables the repair loop.
//
// A disabled repair loop returns false.
//
//	false
func (r *SearchModelRepair) Enabled() bool { return r.gates.Enabled }

// Check reads the serving model deployment once.
//
// While public search is disabled, Check reads nothing and returns. A
// DEPLOYED model ends the stuck episode and deletes the repair record. A
// model stuck for StuckAfter receives one deploy when the repair record
// grants an attempt and a second read still finds it stuck. A failed read
// returns an error.
//
//	nil
func (r *SearchModelRepair) Check(ctx context.Context) error {
	if !r.gates.PublicSearch {
		telemetry.L(ctx).DebugContext(ctx, "search.model_repair.public_disabled")

		return nil
	}

	index, err := r.ports.Index.ServingSearchIndex(ctx)
	if errors.Is(err, searchdomain.ErrNoServingIndex) {
		return nil
	}

	if err != nil {
		return modelRepairFailure(ctx, "read serving search index", err)
	}

	deployment, err := r.ports.Engine.ModelDeployment(ctx, index, r.clock.Now())
	if err != nil {
		return modelRepairFailure(ctx, "read model deployment of index "+index, err)
	}

	if deployment.State == searchdomain.ModelStateDeployed {
		return r.reset(ctx, deployment.ModelID)
	}

	stuckFor := r.clock.Since(deployment.LastUpdated)
	if !deployment.Stuck() || stuckFor < r.settings.StuckAfter {
		telemetry.L(ctx).DebugContext(
			ctx,
			"search.model_repair.waiting",
			slog.String("model_id", deployment.ModelID),
			slog.String("state", deployment.State),
			slog.Int("active_tasks", deployment.ActiveTasks),
			slog.Duration("stuck_for", stuckFor),
		)

		return nil
	}

	claim, err := r.ports.Records.ClaimModelRepair(
		ctx,
		searchdomain.ModelRepairRequest{
			ModelID:     deployment.ModelID,
			Now:         r.clock.Now().UTC(),
			Spacing:     r.settings.AttemptSpacing,
			MaxAttempts: r.settings.MaxAttempts,
		},
	)
	if err != nil {
		return modelRepairFailure(ctx, "claim repair of model "+deployment.ModelID, err)
	}

	if claim.Replaced != "" {
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.model_repair.record_replaced",
			slog.String("old_model_id", claim.Replaced),
			slog.String("model_id", deployment.ModelID),
		)
	}

	if !claim.Granted {
		telemetry.L(ctx).DebugContext(
			ctx,
			"search.model_repair.claim_refused",
			slog.String("model_id", deployment.ModelID),
			slog.Int("attempts", claim.Record.Attempts),
			slog.Duration("last_attempt_age", r.clock.Since(claim.Record.LastAttempt)),
		)

		return nil
	}

	return r.attempt(ctx, index, claim, stuckFor)
}
