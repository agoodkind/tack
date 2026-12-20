package servercli

import (
	"context"

	"github.com/spf13/cobra"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/ops"
	"goodkind.io/tack/internal/version"
)

// emptyInput represents top-level commands without flags or arguments.
type emptyInput struct {
	clispec.InputMarker
}

// buildRoot assembles the cobra command tree. The bare command starts the
// server; serve, migrate, seed, the audit bundle family, and the ops
// maintenance family are subcommands rendered from one declarative registry.
func buildRoot(factory *cli.Factory) *cobra.Command {
	serve := serveOp(factory)
	root := &cobra.Command{
		Use:           "tack",
		Short:         "Tack operator CLI and server",
		Version:       version.Tag(),
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
	}
	root.SetIn(factory.In)
	root.SetOut(factory.Out)
	root.SetErr(factory.Err)
	root.CompletionOptions.DisableDefaultCmd = true
	factory.RegisterGlobalFlags(root)
	factory.SetOperatorIdentitySource(cli.NewOperatorSource(factory))
	clispec.AttachAudit(
		root,
		factory,
		serve.Audit,
		func(ctx context.Context) error {
			return runServer(ctx, factory.Cfg)
		},
	)

	reg := clispec.NewRegistry()
	clispec.Register(reg, serve)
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

func serveOp(factory *cli.Factory) clispec.Operation[emptyInput] {
	return clispec.Operation[emptyInput]{
		Group:    nil,
		Aliases:  nil,
		Hidden:   false,
		Long:     "",
		Examples: nil,
		Args:     nil,
		Params:   nil,
		DryRun:   nil,

		Name: clispec.Name{
			CLIOverride: "",
			Canonical:   "serve",
		},
		Lifetime: clispec.Permanent,
		Audit: audit.Spec{
			Atomic:                     false,
			Reads:                      false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
			Verb:                       string(audit.VerbServerServe),
			Mutates:                    true,
		},
		Short: "Start the HTTP server (the default action with no subcommand)",
		New: func() emptyInput {
			return emptyInput{
				InputMarker: clispec.InputMarker{},
			}
		},
		Run: func(ctx context.Context, _ emptyInput, _ clispec.ResultSink) error {
			return runServer(ctx, factory.Cfg)
		},
	}
}
