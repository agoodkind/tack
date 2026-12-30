package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

func runRepairPreview(
	ctx context.Context,
	factory *cli.Factory,
	input repairPreviewInput,
	sink clispec.ResultSink,
) error {
	repairClass, err := parseRepairClass(input.Class)
	if err != nil {
		return err
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return err
	}
	defer env.Close()
	console, err := NewRepairConsoleFromEnv(env)
	if err != nil {
		return err
	}

	if strings.TrimSpace(input.Manifest) != "" {
		out, manifestErr := previewRepairManifest(ctx, console, repairClass, input.Manifest)
		if manifestErr != nil {
			return manifestErr
		}

		return writeCommandResult(ctx, sink, out)
	}

	nodeID, err := uuid.Parse(strings.TrimSpace(input.NodeID))
	if err != nil {
		slog.ErrorContext(ctx, "repair.preview_bad_node", slog.String("err", err.Error()))

		return fmt.Errorf("repair preview: --node or --manifest is required: %w", err)
	}

	profile, err := readRepairProfileArg(ctx, "repair preview", input.Profile)
	if err != nil {
		return err
	}

	preview, err := console.Preview(
		ctx,
		RepairPreviewInput{Class: repairClass, NodeID: nodeID, Profile: profile},
	)
	if err != nil {
		slog.ErrorContext(ctx, "repair.preview_failed", slog.String("err", err.Error()))

		return fmt.Errorf("repair preview: repair for %s: %w", nodeID, err)
	}

	out := previewOutput{
		ResultMarker: clispec.ResultMarker{},
		Command:      "repair.preview",
		RepairClass:  repairClass,
		Status:       repairPreviewStatus(preview),
		Summary:      preview.Summary,
		Preview:      preview,
		ApplyCommand: "",
		SafeMode:     "preview never writes; apply requires --confirm and --yes",
	}
	if preview.CanApply && preview.ConfirmationToken != "" {
		out.ApplyCommand = fmt.Sprintf(
			"./server ops repair apply --profile %s --class %s --node %s --actor <actor-uuid> --confirm %s --yes",
			input.Profile,
			repairClass,
			nodeID,
			preview.ConfirmationToken,
		)
	}

	return writeCommandResult(ctx, sink, out)
}

func runRepairApply(
	ctx context.Context,
	factory *cli.Factory,
	input repairApplyInput,
	sink clispec.ResultSink,
) error {
	if !input.Yes {
		return errRepairConfirmation
	}

	actorID, err := uuid.Parse(strings.TrimSpace(input.ActorID))
	if err != nil {
		slog.ErrorContext(ctx, "repair.apply_bad_actor", slog.String("err", err.Error()))

		return fmt.Errorf("repair apply: --actor must be a UUID: %w", err)
	}

	repairClass, err := parseRepairClass(input.Class)
	if err != nil {
		return err
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return err
	}
	defer env.Close()
	console, err := NewRepairConsoleFromEnv(env)
	if err != nil {
		return err
	}

	if strings.TrimSpace(input.Manifest) != "" {
		out, manifestErr := applyRepairManifest(ctx, console, repairClass, input.Manifest, actorID)
		if manifestErr != nil {
			return manifestErr
		}

		return writeCommandResult(ctx, sink, out)
	}

	if strings.TrimSpace(input.NodeID) == "" || strings.TrimSpace(input.Confirm) == "" {
		return errRepairNodeRequired
	}

	nodeID, err := uuid.Parse(strings.TrimSpace(input.NodeID))
	if err != nil {
		slog.ErrorContext(ctx, "repair.apply_bad_node", slog.String("err", err.Error()))

		return fmt.Errorf("repair apply: --node must be a UUID: %w", err)
	}

	profile, err := readRepairProfileArg(ctx, "repair apply", input.Profile)
	if err != nil {
		return err
	}

	result, err := console.Apply(
		ctx,
		RepairApplyInput{
			ActorID:           actorID,
			Class:             repairClass,
			ConfirmationToken: input.Confirm,
			NodeID:            nodeID,
			Profile:           profile,
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "repair.apply_failed", slog.String("err", err.Error()))

		return fmt.Errorf("repair apply: repair for %s: %w", nodeID, err)
	}

	out := repairApplyOutput{
		ResultMarker: clispec.ResultMarker{},
		Command:      "repair.apply",
		RepairClass:  repairClass,
		Status:       "applied",
		SafeMode:     "write completed only after matching preview token and explicit --yes",
		Result:       result,
	}

	return writeCommandResult(ctx, sink, out)
}
