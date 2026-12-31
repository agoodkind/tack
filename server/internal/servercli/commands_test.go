package servercli

import (
	"strings"
	"testing"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/runtime/cli"
	"goodkind.io/tack/runtime/clispec"
)

func TestServerCommands(t *testing.T) {
	t.Parallel()

	server := buildRoot(cli.System(&config.Config{}))

	for _, args := range [][]string{{}, {"serve"}} {
		target, _, err := server.Find(args)
		if err != nil || !target.Runnable() ||
			target.Annotations[clispec.AuditVerbAnnotation] != string(audit.VerbServerServe) {
			t.Fatalf("tack %v must start the audited server, got %v", args, err)
		}
	}

	for _, args := range [][]string{
		{"ops", "inspect", "read"},
		{"migrate"},
		{"seed"},
		{"audit", "verify"},
	} {
		server.SetArgs(args)
		if err := server.ExecuteContext(t.Context()); err == nil ||
			!strings.Contains(err.Error(), "unknown command") {
			t.Errorf("tack %v must reject operator commands, got %v", args, err)
		}
	}
}
