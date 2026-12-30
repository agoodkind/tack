package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/schemastatus"
)

// provisionSeedDeferredCode is the error code of a provision run that
// completed every other step and deferred the product seed.
const provisionSeedDeferredCode = "seed_deferred"

// errProvisionSeedDeferred reports that the app container could not run the
// product seed.
var errProvisionSeedDeferred = errors.New(
	"provision: the app container could not run the product seed; run provision again after the app is running",
)

// provisionEvidence is the planned and observed state of one provision step.
type provisionEvidence struct {
	Step         string `json:"step"`
	Redundancy   string `json:"redundancy,omitempty"`
	AllowFDBInit bool   `json:"allow_fdb_init,omitempty"`
	Container    string `json:"container,omitempty"`
}

func (provisionEvidence) isStepEvidence() {}

// runProvisionRecorded runs the ordered first-boot steps and records each
// step: the FoundationDB configuration, the migrations, the audit roles, the
// FoundationDB continuous backup, and the product seed. It stops at the
// first failed step. It returns an incomplete outcome when the app container
// could not run the product seed.
func runProvisionRecorded(
	ctx context.Context,
	cfg *config.Config,
	allowFDBInit bool,
	sink clispec.ResultSink,
	steps audit.StepRecorder,
) (audit.OutcomeDetails, error) {
	cli, err := newDockerClient(ctx)
	if err != nil {
		wrapped := fmt.Errorf("provision docker client: %w", err)
		slog.ErrorContext(
			ctx,
			"provision.docker_client.failed",
			slog.String("err", wrapped.Error()),
		)

		return commandOutcome(audit.OutcomeFailed, commandFailedCode, wrapped), wrapped
	}

	defer func() { _ = cli.Close() }()
	fdbEvidence := provisionEvidence{
		Step:         "fdb",
		Redundancy:   cfg.OpsFDBRedundancyMode,
		AllowFDBInit: allowFDBInit,
		Container:    "",
	}
	if details, err := provisionStateStep(
		ctx,
		steps,
		"foundationdb/cluster",
		fdbEvidence,
		func(ctx context.Context) (string, error) {
			return provisionFDB(ctx, cli, cfg, allowFDBInit)
		},
	); err != nil {
		return details, err
	}

	if _, details, err := schemastatus.ApplyTiDBRecorded(
		ctx,
		cfg.DatabaseURL,
		schemastatus.Guard{ExpectFrom: 0, To: 0},
		steps,
	); err != nil {
		return details, fmt.Errorf("provision migrate: %w", err)
	}

	if cfg.BackupFDBContinuous {
		if details, err := runBackupFDBContinuousInitRecorded(ctx, cfg, steps); err != nil {
			return details, fmt.Errorf("provision fdb continuous backup: %w", err)
		}
	}

	if cfg.SeedEmail == "" || cfg.SeedName == "" {
		slog.InfoContext(
			ctx,
			"provision.seed.skipped",
			slog.String(
				"reason",
				"SEED_EMAIL and SEED_NAME unset; product seed is left to a deliberate run",
			),
		)

		return provisionResult(
			ctx,
			sink,
			"provision complete",
			commandOutcome(audit.OutcomeCompleted, "", nil),
		)
	}

	return provisionSeedRecorded(ctx, cli, cfg, sink, steps)
}
