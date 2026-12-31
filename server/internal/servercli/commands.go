// Package servercli handles HTTP startup for Tack.
package servercli

import (
	"context"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
	"goodkind.io/tack/runtime/command"
)

type emptyInput struct {
	clispec.InputMarker
}

// Run records who started Tack before accepting HTTP requests.
//
// Both `tack` and `tack serve` require --execute to start listening.
//
//	0
func Run() int {
	return command.Run(buildRoot)
}

func buildRoot(factory *cli.Factory) *cobra.Command {
	root := command.Root(factory, "tack", "Serve Tack HTTP requests")
	root.Args = cobra.NoArgs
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
