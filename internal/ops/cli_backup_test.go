package ops

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"goodkind.io/tack/internal/cli"
)

func TestBackupHelpSubcommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "backup",
			args: []string{"help"},
			want: "Subcommands initialize an object-store bucket",
		},
		{
			name: "subcommand",
			args: []string{"help", "buckets-init"},
			want: "Idempotently create the SeaweedFS S3 backup bucket",
		},
	}

	for _, test := range tests {
		t.Run(
			test.name,
			func(t *testing.T) {
				root := &cobra.Command{Use: "tack"}
				ops := &cobra.Command{Use: "ops"}
				ops.AddCommand(backupCommand(&cli.Factory{}))
				root.AddCommand(ops)
				var output bytes.Buffer
				root.SetOut(&output)
				root.SetErr(&output)
				root.SetArgs(append([]string{"ops", "backup"}, test.args...))

				if err := root.Execute(); err != nil {
					t.Fatalf("ops backup %s: %v", strings.Join(test.args, " "), err)
				}

				if !strings.Contains(output.String(), test.want) {
					t.Fatalf("output missing %q: %s", test.want, output.String())
				}
			},
		)
	}
}

// TestBackupSubcommandsPresent locks the surviving subcommand set so a
// rename or accidental deletion fails loudly.
func TestBackupSubcommandsPresent(t *testing.T) {
	cmd := backupCommand(&cli.Factory{})
	want := map[string]bool{
		"buckets-init":        false,
		"fdb-continuous-init": false,
		"staleness-check":     false,
		"restore-version":     false,
		"retention":           false,
	}

	for _, sub := range cmd.Commands() {
		name := strings.Fields(sub.Use)[0]
		if _, ok := want[name]; ok {
			want[name] = true
		}

		if name == "verify" {
			t.Fatal("verify subcommand must be deleted with the manifest machinery")
		}
	}

	for name, seen := range want {
		if !seen {
			t.Fatalf("subcommand %s missing", name)
		}
	}
}
