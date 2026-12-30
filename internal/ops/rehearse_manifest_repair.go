package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/datagen"
)

var (
	errDatagenRepairOperator = errors.New("the operator principal is missing")
	errRepairPreviewCounts   = errors.New("preview counts")
	errRepairApplyCounts     = errors.New("apply counts")
	errRepairRerunCounts     = errors.New("rerun counts")
)

func commitDatagenRepair(
	ctx context.Context,
	factory *cli.Factory,
	result *datagenRepairResult,
) error {
	if err := datagen.ValidateTarget(factory.Cfg); err != nil {
		return datagenRepairFailure(ctx, "validate the target", err)
	}

	principal, ok := audit.OperatorPrincipalFromContext(ctx)
	if !ok {
		return datagenRepairFailure(ctx, "read the operator", errDatagenRepairOperator)
	}

	directory, err := openRepairDirectory(ctx, factory.Cfg.RepairDir)
	if err != nil {
		return datagenRepairFailure(ctx, "open the repair directory", err)
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return datagenRepairFailure(ctx, "open the environment", err)
	}
	defer env.Close()
	fixture, err := datagen.SeedRepairFixture(ctx, env.Stores, env.sqlRepos().members, principal.ID)
	result.OrgID = fixture.OrgID
	if err != nil {
		return datagenRepairFailure(ctx, "seed the repair fixture", err)
	}

	return runDatagenRepairManifest(
		ctx,
		env,
		fixture,
		datagenRepairRequest(fixture, directory),
		result,
	)
}

// runDatagenRepairManifest freezes the request into a manifest, previews it,
// executes it, verifies the results, and executes it again. It stores each
// step result in result and returns an error unless the preview reports
// every entry as planned, the first execution applies every entry, and the
// second execution reports every entry as unchanged. It sets Verified after
// the second execution meets that requirement.
func runDatagenRepairManifest(
	ctx context.Context,
	env *Env,
	fixture datagen.RepairFixture,
	request NodeIntegrityRequest,
	result *datagenRepairResult,
) error {
	repairs := env.Stores.Repairs()
	manifest, err := freezeNodeIntegrityRequest(ctx, repairs, request)
	if err != nil {
		return datagenRepairFailure(ctx, "freeze the manifest", err)
	}

	result.ManifestDigest = manifest.Digest
	preview, err := previewNodeIntegrityManifest(ctx, repairs, manifest)
	result.Preview = &preview
	if err != nil {
		return datagenRepairFailure(ctx, "preview the manifest", err)
	}

	if preview.Counts[RepairPreviewPlanned] != len(manifest.Entries) {
		return datagenRepairFailure(
			ctx,
			"preview the manifest",
			fmt.Errorf(
				"%w %v, want %d planned entries",
				errRepairPreviewCounts,
				preview.Counts,
				len(manifest.Entries),
			),
		)
	}

	applied, err := applyNodeIntegrityManifest(ctx, env, manifest)
	result.Applied = &applied
	if err != nil || applied.Counts[RepairApplyApplied] != len(manifest.Entries) {
		return datagenRepairFailure(
			ctx,
			"execute the manifest",
			errors.Join(
				fmt.Errorf(
					"%w %v, want %d applied entries",
					errRepairApplyCounts,
					applied.Counts,
					len(manifest.Entries),
				),
				err,
			),
		)
	}

	if err := verifyDatagenRepair(ctx, env, fixture, manifest); err != nil {
		return err
	}

	rerun, err := applyNodeIntegrityManifest(ctx, env, manifest)
	result.Rerun = &rerun
	if err != nil || rerun.Counts[RepairApplyUnchanged] != len(manifest.Entries) {
		return datagenRepairFailure(
			ctx,
			"execute the manifest again",
			errors.Join(
				fmt.Errorf(
					"%w %v, want %d unchanged entries",
					errRepairRerunCounts,
					rerun.Counts,
					len(manifest.Entries),
				),
				err,
			),
		)
	}

	result.Verified = true

	return nil
}

func datagenRepairFailure(ctx context.Context, step string, err error) error {
	wrapped := fmt.Errorf("qa datagen repair: %s: %w", step, err)
	slog.ErrorContext(ctx, "qa.datagen.repair_failed", slog.String("err", wrapped.Error()))

	return wrapped
}
