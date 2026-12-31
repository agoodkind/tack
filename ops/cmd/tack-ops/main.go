// Command tack-ops runs the Tack operator commands.
package main

import (
	"log/slog"
	"os"

	"goodkind.io/tack/ops/command"
)

func main() {
	if code := command.Run(command.New); code != 0 {
		slog.Error("cli.exited", slog.String("err", "command failed"), slog.Int("code", code))
		os.Exit(code)
	}
}
