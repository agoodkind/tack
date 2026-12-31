// Command backfillcheck checks the removal dates of one-time commands.
package main

import (
	"log/slog"
	"os"

	"goodkind.io/tack/ops/internal/backfillcheck"
)

func main() {
	code := backfillcheck.Run()
	if code != 0 {
		slog.Error(
			"backfillcheck.failed",
			slog.String("err", "a backfill declaration failed the check"),
			slog.Int("exit", code),
		)
	}

	os.Exit(code)
}
