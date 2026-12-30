// Package cli defines the operator CLI's shared dependency factory and global
// flags. Commands use Factory for configuration and IO streams instead of
// reading package globals or accessing process streams directly.
package cli

import (
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
)

// Output formats selectable with the global --output flag.
const (
	FormatText = "text"
	FormatJSON = "json"
)

// Factory bundles the dependencies a command needs. Cfg is the loaded server
// config; In, Out, and Err are the process streams (overridable in tests);
// output is bound to the persistent --output flag by RegisterGlobalFlags.
type Factory struct {
	Cfg *config.Config
	In  io.Reader
	Out io.Writer
	Err io.Writer

	output                   *string
	operatorID               *string                      //exhaustruct:optional
	operatorEmail            *string                      //exhaustruct:optional
	operatorName             *string                      //exhaustruct:optional
	operatorService          *string                      //exhaustruct:optional
	operatorSession          *string                      //exhaustruct:optional
	deployCommit             *string                      //exhaustruct:optional
	execute                  *bool                        //exhaustruct:optional
	operatorSource           audit.OperatorIdentitySource //exhaustruct:optional
	auditOutbox              audit.OutboxWriter           //exhaustruct:optional
	auditOutboxCloser        auditOutboxCloser            //exhaustruct:optional
	auditInfrastructureProbe audit.InfrastructureProbe    //exhaustruct:optional
	auditReads               audit.ReadLifecycle          //exhaustruct:optional
}

type auditOutboxCloser interface {
	Close()
}

// System builds a Factory wired to the process streams.
//
// Commands read from standard input and write results and diagnostics to
// separate streams.
//
//	&Factory{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}
func System(cfg *config.Config) *Factory {
	return &Factory{
		Cfg:                      cfg,
		In:                       os.Stdin,
		Out:                      os.Stdout,
		Err:                      os.Stderr,
		output:                   nil,
		operatorID:               nil,
		operatorEmail:            nil,
		operatorName:             nil,
		operatorService:          nil,
		operatorSession:          nil,
		deployCommit:             nil,
		execute:                  nil,
		operatorSource:           nil,
		auditOutbox:              nil,
		auditOutboxCloser:        nil,
		auditInfrastructureProbe: nil,
		auditReads:               nil,
	}
}

// OutputFormat reports the selected output format, defaulting to text.
//
// Only the JSON selection changes the default.
//
//	"json"
func (f *Factory) OutputFormat() string {
	if f.output != nil && *f.output == FormatJSON {
		return FormatJSON
	}

	return FormatText
}

// Operator returns the raw values selected by the operator identity flags.
//
// Callers receive the ID, email address, and name in that order.
//
//	"01953503-8ae0-72ff-9088-22cfa722014c", "operator@example.org", "Sam"
func (f *Factory) Operator() (string, string, string) {
	return stringValue(f.operatorID), stringValue(f.operatorEmail), stringValue(f.operatorName)
}

// OperatorService returns the service name selected by the service identity
// flag, empty when the command runs as a human operator.
//
// Automated commands select a service with --operator-service.
//
//	"deployment"
func (f *Factory) OperatorService() string {
	return stringValue(f.operatorService)
}

// OperatorSession returns the agent session identifier selected by the
// session flag, empty when no session was supplied.
//
// Each session identifies one agent run within a service.
//
//	"deploy-42"
func (f *Factory) OperatorSession() string {
	return stringValue(f.operatorSession)
}

// DeployCommit reports the deployment commit after trimming whitespace.
//
// Deployment jobs can supply a branch name or a commit.
//
//	"main"
func (f *Factory) DeployCommit() string {
	return strings.TrimSpace(stringValue(f.deployCommit))
}

// Execute reports whether the operator passed the action gate.
//
// Commands preview changes unless the operator selects --execute.
//
//	true
func (f *Factory) Execute() bool {
	return f.execute != nil && *f.execute
}

// RegisterGlobalFlags installs the persistent global flags on root and
// binds them so every command sees the operator's choices through Factory
// accessors.
//
// Subcommands share the root command's output format and identity flags.
//
//	--output json
func (f *Factory) RegisterGlobalFlags(root *cobra.Command) {
	f.output = root.PersistentFlags().String("output", FormatText, "output format: text or json")
	f.operatorID = root.PersistentFlags().String("operator-id", "", "operator UUID")
	f.operatorEmail = root.PersistentFlags().String("operator-email", "", "operator email")
	f.operatorName = root.PersistentFlags().String("operator-name", "", "operator name")
	f.operatorService = root.PersistentFlags().String(
		"operator-service",
		"",
		"service name for a non-human operator identity; with --operator-id, the service acts for that operator",
	)
	f.operatorSession = root.PersistentFlags().String(
		"operator-session",
		"",
		"agent session identifier; valid only with --operator-service",
	)
	f.deployCommit = root.PersistentFlags().String(
		"deploy-commit",
		"",
		"commit or branch being deployed, supplied by the deploy playbook",
	)
	f.execute = root.PersistentFlags().Bool(
		"execute",
		false,
		"execute the command instead of printing its dry-run",
	)
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}
