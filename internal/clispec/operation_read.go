package clispec

import (
	"context"
	"encoding/json"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
)

// runReadOperation records the attempted read before writing command output.
func runReadOperation[OperationInput Input](
	ctx context.Context,
	factory *cli.Factory,
	operation Operation[OperationInput],
	input OperationInput,
) error {
	encodedInput, err := json.Marshal(input)
	if err != nil {
		return loggedAuditError(ctx, "encode command input", err)
	}

	spec := operation.auditSpec()
	run := operation.Run
	if !factory.Execute() {
		if err := printReadDryRun(
			withDryRunOutput(ctx, dryRunDestination(factory, factory.Out)),
			factory,
			spec,
			encodedInput,
		); err != nil {
			return err
		}

		if operation.DryRun == nil {
			return nil
		}

		run = operation.DryRun
	}

	recordingFactory := *factory
	recordingFactory.SetAuditInfrastructureProbe(nil)
	_, err = RunAuditedRead(
		ctx,
		&recordingFactory,
		spec,
		encodedInput,
		func(ctx context.Context) (audit.OperatorReadOutput, error) {
			runErr := run(ctx, input, NewCLISink(factory))

			return audit.OperatorReadOutput{}, runErr
		},
	)

	return err
}
