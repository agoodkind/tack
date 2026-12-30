// Package main runs the ci-image command.
package main

import (
	"log/slog"
	"os"

	"goodkind.io/tack/ci/internal/image"
)

func main() {
	if err := image.NewCommand().Execute(); err != nil {
		slog.Error("ci-image.failed", slog.Any("error", err))
		os.Exit(1)
	}
}
