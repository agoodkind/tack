// Package command registers audited operations for tack-ops.
package command

import (
	"github.com/spf13/cobra"

	"goodkind.io/tack/ops"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
	"goodkind.io/tack/runtime/command"
)

// New builds the operator command tree.
//
// Commands use cli.Factory to identify operators and record audit events.
//
//	&cobra.Command{Use: "tack-ops"}
func New(factory *cli.Factory) *cobra.Command {
	root := command.Root(factory, "tack-ops", "Tack operator CLI")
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
