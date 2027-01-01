// Command tack-ops runs the Tack operator commands.
package main

import (
	"log/slog"
	"os"

	operator "goodkind.io/tack/ops/command"
	"goodkind.io/tack/runtime/command"
)

func main() {
	if code := command.Run(operator.New); code != 0 {
		slog.Error("cli.exited", slog.String("err", "command failed"), slog.Int("code", code))
		os.Exit(code)
	}
}
