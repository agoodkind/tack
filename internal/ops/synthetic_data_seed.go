package ops

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/datagen"
)

func runDatagenSeed(
	ctx context.Context,
	factory *cli.Factory,
	input datagenSeedInput,
	sink clispec.ResultSink,
) error {
	if input.Commit {
		if err := datagen.ValidateTarget(factory.Cfg); err != nil {
			slog.ErrorContext(ctx, "qa.datagen.seed_target_invalid", slog.Any("err", err))

			return fmt.Errorf("qa datagen seed: validate target: %w", err)
		}
	}

	started := clock.Now().UTC()
	summary, err := datagen.RunSeed(
		ctx,
		factory.Cfg,
		datagen.SeedRunOptions{
			Scale:          input.Scale,
			Seed:           int64(input.Seed),
			Commit:         input.Commit,
			RedactAuditPII: input.RedactAuditPII,
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "qa.datagen.seed_failed", slog.String("err", err.Error()))

		return fmt.Errorf("qa datagen seed: %w", err)
	}

	result := datagenSeedResult{
		ResultMarker:         clispec.ResultMarker{},
		Command:              "ops.qa.datagen.seed",
		Scale:                summary.Scale,
		Seed:                 summary.Seed,
		DryRun:               summary.DryRun,
		ToolCalls:            summary.ToolCalls,
		Created:              summary.Created,
		Reused:               summary.Reused,
		Workspaces:           summary.Workspaces,
		Projects:             summary.Projects,
		Issues:               summary.Issues,
		AuditConsumerOffsets: nil,
		LedgerVerbs:          nil,
		SearchAccessVerbs:    nil,
		SearchSettingsVerbs:  nil,
		CommitOrder:          nil,
		ManifestVerification: nil,
	}
	if input.Commit {
		if err := readSeedAuditReports(ctx, factory, input, &result); err != nil {
			return fmt.Errorf("qa datagen seed: %w", err)
		}

		result.ManifestVerification, err = verifyDatagenManifest(
			ctx,
			factory,
			summary.ManifestOrgID,
			summary.ManifestRequestID,
			started,
		)
		if err != nil {
			return fmt.Errorf("qa datagen seed: %w", err)
		}
	}

	return writeCommandResult(ctx, sink, result)
}

func readSeedAuditReports(
	ctx context.Context,
	factory *cli.Factory,
	input datagenSeedInput,
	result *datagenSeedResult,
) error {
	offsets, err := readAuditConsumerOffsets(ctx, factory)
	if err != nil {
		return err
	}

	result.AuditConsumerOffsets = &offsets
	verbs, err := readDatagenLedgerVerbs(ctx, factory)
	if err != nil {
		return err
	}

	result.LedgerVerbs = &verbs
	accessVerbs, err := readDatagenSearchAccessVerbs(ctx, factory)
	if err != nil {
		return err
	}

	result.SearchAccessVerbs = &accessVerbs
	settingsVerbs, err := readDatagenSearchSettingsVerbs(ctx, factory)
	if err != nil {
		return err
	}

	result.SearchSettingsVerbs = &settingsVerbs
	order, err := readDatagenCommitOrder(
		ctx,
		factory,
		input.Scale,
		int64(input.Seed),
		clock.Now().UTC(),
	)
	if err != nil {
		return err
	}

	result.CommitOrder = &order

	return nil
}
