// Package servercli starts the HTTP server and registers the operator commands.
package servercli

import (
	"context"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/ops/cli"
	"goodkind.io/tack/ops/clispec"
	"goodkind.io/tack/ops/command"
)

type emptyInput struct {
	clispec.InputMarker
}

// Run starts the server or executes an operator command.
//
// A bare invocation starts the HTTP server.
//
//	0
func Run() int {
	return command.Run(buildRoot)
}

func buildRoot(factory *cli.Factory) *cobra.Command {
	root := command.New(factory)
	root.Use = "tack"
	root.Args = cobra.NoArgs
	root.Short = "Tack operator CLI and server"
	serve := serveOp(factory)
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

	for _, child := range clispec.RenderCobra(reg, factory) {
		root.AddCommand(child)
	}

	return root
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
