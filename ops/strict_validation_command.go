package ops

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
)

// StrictValidationOutput is the JSON result of ops verify strict-validation.
type StrictValidationOutput struct {
	clispec.ResultMarker

	Command string `json:"command"`
	DryRun  bool   `json:"dry_run"`
	// MaxViolations is the --max-violations value of the run.
	MaxViolations int                    `json:"max_violations"`
	Result        StrictValidationReport `json:"result"`
}

type strictValidationInput struct {
	clispec.InputMarker

	MaxViolations int
}

func strictValidationOp(factory *cli.Factory) clispec.Operation[strictValidationInput] {
	return clispec.Operation[strictValidationInput]{
		Name:     clispec.Name{Canonical: "strict-validation", CLIOverride: ""},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Verb:                       string(audit.VerbOpsStrictValidation),
			Mutates:                    true,
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		Group:   verifyGroup,
		Aliases: nil,
		Hidden:  false,
		Short:   "Validate every node record and activate strict validation of ordinary writes",
		Long: "A dry run checks each node against its organization’s schema and tracks " +
			"concurrent writes. Tack counts all invalid records and lists " +
			"up to --max-violations in order by organization ID and node ID. " +
			"Invalid records do not cause a dry run to fail.\n\n" +
			"Before activation, run tack-ops ops deploy verify --execute on every guest " +
			"running Tack’s app service. Proceed only if every guest passes.\n\n" +
			"With --execute, Tack stops with an error if any record fails validation. " +
			"Otherwise, one transaction checks for concurrent writes again and activates " +
			"strict validation for every organization in this FoundationDB cluster. " +
			"Tack cannot undo activation.",
		Examples: nil,
		Args:     nil,
		Params: []clispec.Param[strictValidationInput]{
			clispec.IntParam(
				"max-violations",
				fmt.Sprintf(
					"how many invalid records the report lists, from 1 through %d",
					maxReportedViolations,
				),
				defaultReportedViolations,
				func(input *strictValidationInput, value int) { input.MaxViolations = value },
			),
		},
		New: func() strictValidationInput {
			return strictValidationInput{
				InputMarker:   clispec.InputMarker{},
				MaxViolations: defaultReportedViolations,
			}
		},
		DryRun: func(ctx context.Context, input strictValidationInput, sink clispec.ResultSink) error {
			return runStrictValidationCommand(ctx, factory, input, sink, false)
		},
		Run: func(ctx context.Context, input strictValidationInput, sink clispec.ResultSink) error {
			return runStrictValidationCommand(ctx, factory, input, sink, true)
		},
	}
}

func runStrictValidationCommand(
	ctx context.Context,
	factory *cli.Factory,
	input strictValidationInput,
	sink clispec.ResultSink,
	execute bool,
) error {
	if err := checkReportedViolations(ctx, input.MaxViolations); err != nil {
		return err
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		slog.ErrorContext(ctx, "strict.environment_failed", slog.String("err", err.Error()))

		return fmt.Errorf("open the strict validation environment: %w", err)
	}
	defer env.Close()
	schemas := storeSchemaSource{
		nodeTypes:    env.Stores.NodeTypes,
		propertyDefs: env.Stores.PropertyDefs,
	}
	report, runErr := RunStrictValidation(
		ctx,
		env.Stores.Nodes,
		schemas,
		execute,
		input.MaxViolations,
	)
	output := StrictValidationOutput{
		ResultMarker:  clispec.ResultMarker{},
		Command:       "ops.verify.strict-validation",
		DryRun:        !execute,
		MaxViolations: input.MaxViolations,
		Result:        report,
	}
	if err := clispec.WriteJSONValue(ctx, sink, output); err != nil {
		slog.ErrorContext(ctx, "strict.report_failed", slog.String("err", err.Error()))

		return fmt.Errorf("write the strict validation report: %w", err)
	}

	return runErr
}
