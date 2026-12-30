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

func runVerifyNode(
	ctx context.Context,
	factory *cli.Factory,
	input verifyNodeInput,
	sink clispec.ResultSink,
) error {
	nodeID, err := uuid.Parse(strings.TrimSpace(input.NodeID))
	if err != nil {
		slog.ErrorContext(ctx, "verify.node_bad_node", slog.String("err", err.Error()))

		return fmt.Errorf("verify node: --node must be a UUID: %w", err)
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return err
	}
	defer env.Close()
	report, err := env.Stores.Inspect.QueryNodeRecords(ctx, nodeID)
	if err != nil {
		slog.ErrorContext(ctx, "verify.node_query_failed", slog.String("err", err.Error()))

		return fmt.Errorf("verify node: inspect node %s: %w", nodeID, err)
	}

	selectedNode := selectRepairNode(report)
	checks := repairInspectionChecks(selectedNode, report)
	status := "ok"

	for _, check := range checks {
		if !check.OK {
			status = "failed"

			break
		}
	}

	result := repairVerifyResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "verify.node",
		NodeID:       nodeID,
		RepairClass:  RepairClass(""),
		Status:       status,
		Checks:       checks,
		Warnings:     selectedNode.Warnings,
		Records:      nil,
	}
	if strings.TrimSpace(input.Class) != "" {
		if err := verifyRepairPreview(ctx, env, input, nodeID, &result); err != nil {
			return err
		}
	}

	if input.Records {
		result.Records = report
	}

	return writeCommandResult(ctx, sink, result)
}

func runValidateNode(
	ctx context.Context,
	factory *cli.Factory,
	input validateNodeInput,
	sink clispec.ResultSink,
) error {
	nodeID, err := uuid.Parse(strings.TrimSpace(input.NodeID))
	if err != nil {
		slog.ErrorContext(ctx, "validate.node_bad_node", slog.String("err", err.Error()))

		return fmt.Errorf("validate node: --node must be a UUID: %w", err)
	}

	repairClass, err := parseRepairClass(input.Class)
	if err != nil {
		return err
	}

	profile, err := readRepairProfileArg(ctx, "validate node", input.Profile)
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

	preview, err := console.Preview(
		ctx,
		RepairPreviewInput{Class: repairClass, NodeID: nodeID, Profile: profile},
	)
	if err != nil {
		slog.ErrorContext(ctx, "validate.node_preview_failed", slog.String("err", err.Error()))

		return fmt.Errorf("validate node: preview repair for %s: %w", nodeID, err)
	}

	checks := []repairCheck{
		{Name: "repair_class_supported", OK: true, Details: string(repairClass)},
		{
			Name:    "node_requires_repair",
			OK:      preview.NeedsRepair,
			Details: repairNeedDetails(preview),
		},
		{
			Name:    "repair_can_apply",
			OK:      !preview.NeedsRepair || preview.CanApply,
			Details: preview.Summary,
		},
	}
	result := repairValidateResult{
		ResultMarker: clispec.ResultMarker{},
		Command:      "validate.node",
		NodeID:       nodeID.String(),
		RepairClass:  repairClass,
		Status:       repairPreviewStatus(preview),
		Summary:      preview.Summary,
		Checks:       checks,
		Preview:      preview,
	}

	return writeCommandResult(ctx, sink, result)
}
