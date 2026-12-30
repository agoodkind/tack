// Package clispec defines typed operator commands and renders them with Cobra.
package clispec

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
)

// Input limits command registration to types that embed InputMarker.
type Input interface {
	isClispecInput()
}

// InputMarker satisfies Input when a command input embeds it.
type InputMarker struct{}

func (InputMarker) isClispecInput() {}

// Name selects the terminal verb from CLIOverride when nonempty.
// Otherwise, the renderer replaces underscores in Canonical with hyphens.
type Name struct {
	Canonical   string
	CLIOverride string //exhaustruct:optional
}

// CLI returns the terminal command word.
//
// CLI replaces underscores with hyphens unless CLIOverride supplies a name.
//
//	"verify"
func (n Name) CLI() string {
	if n.CLIOverride != "" {
		return n.CLIOverride
	}

	return strings.ReplaceAll(n.Canonical, "_", "-")
}

// Group defines a parent command for operations that share its pointer.
// Parent defines the next ancestor in a chain of nested commands.
type Group struct {
	Use    string
	Short  string
	Long   string //exhaustruct:optional
	Parent *Group //exhaustruct:optional
}

// Operation defines a command with typed input. Args and Params assign values
// to OperationInput before Run receives it. New supplies input defaults.
// Run writes results through the sink and does not depend on Cobra types.
// Aliases register alternate terminal spellings.
type Operation[OperationInput Input] struct {
	Name Name
	// Lifetime specifies Permanent for a product command or records a ticket
	// and removal date for a backfill. Backfill commands use the once- prefix
	// under a backfill group. The build fails after the removal date.
	Lifetime Lifetime
	Group    *Group     //exhaustruct:optional
	Audit    audit.Spec //exhaustruct:optional
	Aliases  []string   //exhaustruct:optional
	Hidden   bool       //exhaustruct:optional
	Short    string
	Long     string                  //exhaustruct:optional
	Examples []string                //exhaustruct:optional
	Args     []Arg[OperationInput]   //exhaustruct:optional
	Params   []Param[OperationInput] //exhaustruct:optional
	New      func() OperationInput
	// DryRun reports planned work after the shared audit check validates the
	// operator identity. It must not write state. The check records each dry
	// run as an operator read before printing the preview.
	DryRun func(ctx context.Context, in OperationInput, sink ResultSink) error //exhaustruct:optional
	Run    func(ctx context.Context, in OperationInput, sink ResultSink) error
}

// renderable provides non-generic methods for rendering an Operation.
type renderable interface {
	renderParent(backfills backfillGroups) *Group
	auditSpec() audit.Spec
	cobraCommand(f *cli.Factory) *cobra.Command
}

func (op Operation[OperationInput]) auditSpec() audit.Spec { return op.Audit }

// Registry stores operations and handwritten terminal command constructors.
type Registry struct {
	ops         []renderable
	handwritten []HandwrittenCommand
}

// HandwrittenCommand registers a command constructor without a typed input.
// Group specifies its parent. A nil Group registers a top-level command.
type HandwrittenCommand struct {
	Group *Group
	Build func(f *cli.Factory) *cobra.Command
}

// NewRegistry returns an empty registry.
//
// Callers add operations before rendering the command tree.
//
//	&Registry{}
func NewRegistry() *Registry {
	return &Registry{ops: nil, handwritten: nil}
}

// Register adds one operation.
//
// RenderCobra uses the operation definition to build a command.
//
//	"inspect"
func Register[OperationInput Input](r *Registry, op Operation[OperationInput]) {
	r.ops = append(r.ops, op)
}

// AddHandwritten adds one handwritten command constructor.
//
// RenderCobra calls the constructor when building the command tree.
//
//	HandwrittenCommand{}
func (r *Registry) AddHandwritten(h HandwrittenCommand) {
	r.handwritten = append(r.handwritten, h)
}
