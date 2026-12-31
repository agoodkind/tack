// Command server runs the Tack operator CLI and HTTP server.
package main

import (
	"log/slog"
	"os"

	"goodkind.io/tack/server/internal/servercli"
)

func main() {
	if code := servercli.Run(); code != 0 {
		slog.Error("cli.exited", slog.String("err", "command failed"), slog.Int("code", code))
		os.Exit(code)
	}
}
