package clispec

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
)

// AuditVerbAnnotation stores a command's audit verb in Cobra metadata.
const AuditVerbAnnotation = "audit_verb"

// AuditClassAnnotation is the Cobra annotation key for the audit class a
// command records. Its value is read, mutation, or external, or an empty string
// when the command does not record audit events.
const AuditClassAnnotation = "audit_class"

// GroupAnnotation marks a Cobra help-only command group.
const GroupAnnotation = "clispec_group"

// RenderCobra turns the registry into top-level cobra commands.
//
// Operations and handwritten commands attach under their group, and parents
// are created once per *Group value.
//
//	[]*cobra.Command{}
func RenderCobra(reg *Registry, factory *cli.Factory) []*cobra.Command {
	parents := map[*Group]*cobra.Command{}
	var tops []*cobra.Command

	var ensure func(g *Group) *cobra.Command
	ensure = func(group *Group) *cobra.Command {
		if c, ok := parents[group]; ok {
			return c
		}

		command := newGroupCommand(group)
		parents[group] = command
		if group.Parent == nil {
			tops = append(tops, command)
		} else {
			ensure(group.Parent).AddCommand(command)
		}

		return command
	}

	backfills := backfillGroups{}

	for _, op := range reg.ops {
		cmd := op.cobraCommand(factory)
		if g := op.renderParent(backfills); g != nil {
			ensure(g).AddCommand(cmd)
		} else {
			tops = append(tops, cmd)
		}
	}

	for _, h := range reg.handwritten {
		cmd := h.Build(factory)
		if h.Group != nil {
			ensure(h.Group).AddCommand(cmd)
		} else {
			tops = append(tops, cmd)
		}
	}

	return tops
}

// cobraCommand renders one operation. Flags come from the parameters, the
// positional placeholders and exact count come from the arguments, and RunE
// decodes both into a fresh input before calling the work function.
func (op Operation[OperationInput]) cobraCommand(factory *cli.Factory) *cobra.Command {
	var use strings.Builder
	use.WriteString(op.terminalName())

	for _, arg := range op.Args {
		use.WriteString(" ")
		use.WriteString(arg.placeholder())
	}

	cmd := &cobra.Command{
		Use:     use.String(),
		Aliases: op.Aliases,
		Hidden:  op.Hidden,
		Short:   op.Short,
		Long:    op.longHelp(),
		Example: strings.Join(op.Examples, "\n"),
		Args:    cobra.ExactArgs(len(op.Args)),
		Annotations: map[string]string{
			AuditVerbAnnotation:  op.Audit.Verb,
			AuditClassAnnotation: string(op.Audit.Class),
		},
	}

	applies := make([]func(in *OperationInput), 0, len(op.Params))
	for _, param := range op.Params {
		applies = append(applies, registerFlag(cmd, param))
	}

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		defer applyHangupPolicy(cmd.Context(), op.auditSpec(), factory.Execute())()

		input := op.New()
		for i, arg := range op.Args {
			arg.bind(&input, args[i])
		}

		for _, apply := range applies {
			apply(&input)
		}

		ctx, err := inputContext(cmd.Context(), op.auditSpec().Verb, input)
		if err != nil {
			return err
		}

		if op.auditSpec().Class == audit.OperationRead {
			return runReadOperation(ctx, factory, op, input)
		}

		if !factory.Execute() && op.DryRun != nil {
			err := RunAudited(
				ctx,
				dryRunDestination(factory, factory.Out),
				op.auditSpec(),
				factory.Audit().Identity,
				factory.DeployCommit(),
				false,
				factory.Audit().Outbox,
				factory.AuditInfrastructureProbe(),
				func(context.Context) error { return nil },
			)
			if err != nil {
				return err
			}

			return RunRecordedPreview(
				ctx,
				factory,
				PreviewSpec(op.auditSpec()),
				json.RawMessage("{}"),
				func(ctx context.Context, sink ResultSink) error {
					return op.DryRun(ctx, input, sink)
				},
			)
		}

		return RunAudited(
			ctx,
			dryRunDestination(factory, factory.Out),
			op.auditSpec(),
			factory.Audit().Identity,
			factory.DeployCommit(),
			factory.Execute(),
			factory.Audit().Outbox,
			factory.AuditInfrastructureProbe(),
			func(ctx context.Context) error {
				return op.Run(ctx, input, NewCLISink(factory))
			},
		)
	}

	return cmd
}
