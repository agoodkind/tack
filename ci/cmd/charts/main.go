// Command ci-charts runs the Tack OCI Helm chart CLI.
package main

import (
	"log/slog"
	"os"

	"goodkind.io/tack/ci/internal/charts"
)

func main() {
	if err := charts.Run(); err != nil {
		slog.Error("ci-charts.exited", slog.Any("err", err))
		os.Exit(1)
	}
}
