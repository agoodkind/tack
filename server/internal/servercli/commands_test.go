package servercli

import (
	"testing"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/ops/cli"
	"goodkind.io/tack/ops/clispec"
	"goodkind.io/tack/ops/command"
)

func TestServerCommands(t *testing.T) {
	t.Parallel()

	server := buildRoot(cli.System(&config.Config{}))
	operator := command.New(cli.System(&config.Config{}))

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
		legacy, _, err := server.Find(args)
		if err != nil {
			t.Fatalf("tack %v: %v", args, err)
		}

		standalone, _, err := operator.Find(args)
		if err != nil {
			t.Fatalf("tack-ops %v: %v", args, err)
		}

		verb := legacy.Annotations[clispec.AuditVerbAnnotation]
		if verb == "" || standalone.Annotations[clispec.AuditVerbAnnotation] != verb {
			t.Errorf("tack-ops %v must use the server audit verb %q", args, verb)
		}
	}
}
