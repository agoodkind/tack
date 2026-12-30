package clispec

import (
	"context"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
)

// AttachAudit adds audit metadata and an audited RunE to a Cobra command.
//
// The audit record identifies the command before its handler runs.
//
//	cobra.Command{Use: "inspect"}
func AttachAudit(
	cmd *cobra.Command,
	factory *cli.Factory,
	spec audit.Spec,
	run func(context.Context) error,
) {
	if cmd.Annotations == nil {
		cmd.Annotations = make(map[string]string)
	}

	cmd.Annotations[AuditVerbAnnotation] = spec.Verb
	cmd.Annotations[AuditClassAnnotation] = string(spec.Class)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		defer applyHangupPolicy(cmd.Context(), spec, factory.Execute())()

		return RunAudited(
			cmd.Context(),
			dryRunDestination(factory, cmd.OutOrStdout()),
			spec,
			factory.Audit().Identity,
			factory.DeployCommit(),
			factory.Execute(),
			factory.Audit().Outbox,
			factory.AuditInfrastructureProbe(),
			run,
		)
	}
}
