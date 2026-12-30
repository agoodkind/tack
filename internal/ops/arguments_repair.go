package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

var errRepairProfileRequired = errors.New("--profile is required")

// parseRepairClass parses a repair class and returns errors to the command
// instead of exiting the process.
func parseRepairClass(raw string) (RepairClass, error) {
	repairClass, err := ParseRepairClass(raw)
	if err != nil {
		return RepairClass(""), err
	}

	return repairClass, nil
}

// readRepairProfileArg reads a required repair profile file for a command.
func readRepairProfileArg(
	ctx context.Context,
	command string,
	path string,
) (*RepairReferenceProfile, error) {
	if strings.TrimSpace(path) == "" {
		slog.ErrorContext(
			ctx,
			"repair.profile_missing",
			slog.String("command", command),
			slog.Any("err", errRepairProfileRequired),
		)

		return nil, fmt.Errorf("%s: %w", command, errRepairProfileRequired)
	}

	profile, err := readRepairProfile(ctx, path)
	if err != nil {
		return nil, err
	}

	return profile, nil
}

type verifyNodeInput struct {
	clispec.InputMarker

	NodeID  string
	Class   string
	Profile string
	Records bool
}

func verifyNodeOp(factory *cli.Factory) clispec.Operation[verifyNodeInput] {
	return clispec.Operation[verifyNodeInput]{
		Name:     clispec.Name{Canonical: referenceRepairNodeEntity, CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit:    verifyNodeSpec(),
		Group:    verifyGroup,
		Aliases:  nil,
		Hidden:   false,
		Short:    "Check node consistency and constraints",
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[verifyNodeInput]{
			clispec.StringParam(
				referenceRepairNodeEntity,
				"node UUID",
				"",
				true,
				func(in *verifyNodeInput, v string) { in.NodeID = v },
			),
			clispec.StringParam(
				"class",
				"optional repair class",
				"",
				false,
				func(in *verifyNodeInput, v string) { in.Class = v },
			),
			clispec.StringParam(
				"profile",
				"repair profile JSON file",
				"",
				false,
				func(in *verifyNodeInput, v string) { in.Profile = v },
			),
			clispec.BoolParam(
				"records",
				"include raw inspection rows",
				false,
				func(in *verifyNodeInput, v bool) { in.Records = v },
			),
		},
		New: func() verifyNodeInput {
			return verifyNodeInput{
				InputMarker: clispec.InputMarker{},
				NodeID:      "",
				Class:       "",
				Profile:     "",
				Records:     false,
			}
		},
		Run: func(ctx context.Context, input verifyNodeInput, sink clispec.ResultSink) error {
			return runVerifyNode(ctx, factory, input, sink)
		},

		DryRun: nil,
	}
}

// verifyRepairPreview adds the repair_preview check for nodeID to result. A
// failed preview marks result as failed and does not end the command.
func verifyRepairPreview(
	ctx context.Context,
	env *Env,
	input verifyNodeInput,
	nodeID uuid.UUID,
	result *repairVerifyResult,
) error {
	repairClass, err := parseRepairClass(input.Class)
	if err != nil {
		return err
	}

	profile, err := readRepairProfileArg(ctx, "verify node", input.Profile)
	if err != nil {
		return err
	}

	result.RepairClass = repairClass
	console, err := NewRepairConsoleFromEnv(env)
	if err != nil {
		return err
	}

	preview, previewErr := console.Preview(
		ctx,
		RepairPreviewInput{Class: repairClass, NodeID: nodeID, Profile: profile},
	)
	check := repairCheck{Name: "repair_preview", OK: previewErr == nil, Details: ""}
	if previewErr != nil {
		result.Status = "failed"
		check.Details = previewErr.Error()
	} else {
		check.Details = repairPreviewStatus(preview) + ": " + preview.Summary
	}

	result.Checks = append(result.Checks, check)

	return nil
}
