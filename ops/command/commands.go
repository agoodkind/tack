package command

import (
	"github.com/spf13/cobra"

	"goodkind.io/tack/core/version"
	"goodkind.io/tack/ops"
	"goodkind.io/tack/ops/cli"
	"goodkind.io/tack/ops/clispec"
)

// New builds the operator command tree.
//
// Both executables use the factory for identity and audit recording.
//
//	&cobra.Command{Use: "tack-ops"}
func New(factory *cli.Factory) *cobra.Command {
	root := &cobra.Command{
		Use:           "tack-ops",
		Short:         "Tack operator CLI",
		Version:       version.Tag(),
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetIn(factory.In)
	root.SetOut(factory.Out)
	root.SetErr(factory.Err)
	root.CompletionOptions.DisableDefaultCmd = true
	factory.RegisterGlobalFlags(root)
	factory.SetOperatorIdentitySource(cli.NewOperatorSource(factory))

	reg := clispec.NewRegistry()
	reg.AddHandwritten(clispec.HandwrittenCommand{
		Group: nil,
		Build: migrateCommand,
	})
	clispec.Register(reg, seedOp(factory))
	registerAudit(reg, factory)
	ops.RegisterCommands(reg, factory)

	for _, command := range clispec.RenderCobra(reg, factory) {
		root.AddCommand(command)
	}

	return root
}

func configureAuditOutbox(factory *cli.Factory) {
	configureTiDBAuditOutbox(factory)
}
