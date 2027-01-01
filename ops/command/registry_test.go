package command

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
)

func TestEveryRegisteredCommandDeclaresAuditVerb(t *testing.T) {
	factory := &cli.Factory{
		Cfg: &config.Config{},
		In:  strings.NewReader(""),
		Out: &bytes.Buffer{},
		Err: &bytes.Buffer{},
	}
	root := New(factory)
	assertCommandAuditVerb(t, root)
	if root.Runnable() {
		t.Fatal("tack-ops must require a subcommand")
	}

	root.SetArgs([]string{"serve"})
	if err := root.Execute(); err == nil {
		t.Fatal("tack-ops must reject serve")
	}
}

func assertCommandAuditVerb(t *testing.T, command *cobra.Command) {
	t.Helper()
	if command.Name() != "help" && command.Annotations[clispec.GroupAnnotation] != "true" &&
		command.RunE != nil {
		verb := command.Annotations[clispec.AuditVerbAnnotation]
		if verb == "" {
			t.Errorf("command %q does not declare an audit verb", command.CommandPath())
		}
	}

	for _, child := range command.Commands() {
		assertCommandAuditVerb(t, child)
	}
}
