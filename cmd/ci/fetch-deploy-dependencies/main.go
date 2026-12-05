// Package main stages upstream packages for the Tack release.
package main

import (
	"log/slog"
	"os"

	"goodkind.io/tack/internal/ci/deploybundle"
)

func main() {
	slog.Info("deploy_bundle.staging")
	os.Exit(deploybundle.Run())
}
