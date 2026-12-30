package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/moby/moby/client"
)

// fdbcli runs one command inside the cluster's container. The CLI timeout
// bounds execution when the cluster cannot respond.
func fdbcli(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	command string,
) (string, int, error) {
	return execInContainer(
		ctx,
		cli,
		containerName,
		[]string{
			"fdbcli",
			"-C",
			containerClusterFile,
			"--timeout",
			"20",
			"--exec",
			command,
		},
	)
}

// writeClusterFile stores the cluster file under the user cache directory
// in a container-specific directory and records it for Release.
// cmd/testenv preserves the directory for operators to use after the
// command exits.
func writeClusterFile(ctx context.Context, containerName string, contents []byte) (string, error) {
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		cacheRoot = os.TempDir()
	}

	directory := filepath.Join(cacheRoot, "tack-testenv", containerName)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.foundationdb.cluster_file_failed",
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("create %s: %w", directory, err)
	}

	ownDirectory(directory)
	path := filepath.Join(directory, "fdb.cluster")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.foundationdb.cluster_file_failed",
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("write %s: %w", path, err)
	}

	return path, nil
}
