package clispec

import (
	"context"
	"encoding/json"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
)

// AttachRead sets audit metadata and RunE on a handwritten Cobra command
// that reads state.
//
// When the operator passes --execute, RunE encodes input, calls
// RunAuditedRead with read, and writes the returned payload as text.
// Without --execute, RunE validates the target and operator and prints the
// dry-run preamble without calling read.
//
//	cobra.Command{Use: "inspect"}
func AttachRead(
	cmd *cobra.Command,
	factory *cli.Factory,
	spec audit.Spec,
	input func() (json.RawMessage, error),
	read OperatorRead,
) {
	if cmd.Annotations == nil {
		cmd.Annotations = make(map[string]string)
	}

	cmd.Annotations[AuditVerbAnnotation] = spec.Verb
	cmd.Annotations[AuditClassAnnotation] = string(spec.Class)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		encoded, err := input()
		if err != nil {
			return loggedAuditError(ctx, "encode command input", err)
		}

		if !factory.Execute() {
			return printReadDryRun(
				withDryRunOutput(ctx, dryRunDestination(factory, cmd.OutOrStdout())),
				factory,
				spec,
				encoded,
			)
		}

		payload, err := RunAuditedRead(ctx, factory, spec, encoded, read)
		if err != nil {
			return err
		}

		return NewCLISink(factory).WriteText(ctx, string(payload))
	}
}

// printReadDryRun selects the target and resolves the operator, then prints
// the dry-run preamble.
func printReadDryRun(
	ctx context.Context,
	factory *cli.Factory,
	spec audit.Spec,
	input json.RawMessage,
) error {
	if _, _, err := operationTarget(ctx, spec, input); err != nil {
		return err
	}

	source := factory.Audit().Identity
	if source == nil {
		return loggedAuditError(ctx, "resolve operator", errOperatorIdentitySourceIsNil)
	}

	principal, err := source.Resolve(ctx)
	if err != nil {
		return loggedAuditError(ctx, "resolve operator", err)
	}

	return printDryRun(ctx, principal, spec)
}
