package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/moby/moby/client"
	"goodkind.io/tack/core/config"
)

// runStoreCLI runs fdbcli against this guest's cluster file and returns its
// output. A nonzero exit returns an error rather than reporting a successful
// configuration change.
func runStoreCLI(ctx context.Context, cfg *config.Config, command string) (string, error) {
	cli, err := newDockerClient(ctx)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.store.docker_client_failed",
			slog.String("command", command),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("store cli docker client: %w", err)
	}

	defer func() { _ = cli.Close() }()

	return runStoreCLIWith(ctx, cli, cfg, command)
}

// runStoreCLIWith runs a command using a caller-owned Docker client.
func runStoreCLIWith(
	ctx context.Context,
	cli *client.Client,
	cfg *config.Config,
	command string,
) (string, error) {
	output, exitCode, err := readStoreCLI(ctx, cli, cfg, command)
	if err != nil {
		return "", err
	}

	if exitCode != 0 {
		exitErr := &opsError{
			message: fmt.Sprintf("store %q exited %d: %s", command, exitCode, output),
		}
		slog.ErrorContext(
			ctx,
			"ops.store.cli_nonzero",
			slog.String("command", command),
			slog.Int("code", exitCode),
			slog.String("err", exitErr.Error()),
		)

		return output, exitErr
	}

	return output, nil
}

// readStoreCLI returns fdbcli output and exit status separately. An unavailable
// or unconfigured cluster can produce a nonzero status. Only a failure to run
// the container returns an error here.
func readStoreCLI(
	ctx context.Context,
	cli *client.Client,
	cfg *config.Config,
	command string,
) (string, int, error) {
	res, err := runOneShot(ctx, cli, slog.Default(), storeCLIOptions(cfg, command))
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.store.cli_failed",
			slog.String("command", command),
			slog.String("err", err.Error()),
		)

		return "", 0, fmt.Errorf("store %q: %w", command, err)
	}

	return strings.TrimSpace(res.Stdout + res.Stderr), res.ExitCode, nil
}

// storeCLIOptions builds a one-shot command using TACK_OPS_FDB_CLUSTER_DIR.
func storeCLIOptions(cfg *config.Config, command string) runOneShotOptions {
	return runOneShotOptions{
		Image:      cfg.BackupFDBImage,
		Network:    cfg.BackupFDBNetwork,
		Name:       "",
		Entrypoint: []string{"/usr/bin/fdbcli"},
		Cmd: []string{
			"-C",
			storeClusterFile,
			"--timeout",
			strconv.Itoa(storeCLITimeoutSeconds),
			"--exec",
			command,
		},
		Env:        []string{"FDB_CLUSTER_FILE=" + storeClusterFile},
		Binds:      []string{cfg.OpsFDBClusterDir + ":" + storeClusterMountPath},
		ExtraHosts: nil,

		User:          "",
		PrivateFiles:  nil,
		PrivateOutput: false,
	}
}

// fdbClusterReadOnlyBind mounts TACK_OPS_FDB_CLUSTER_DIR at /etc/foundationdb
// without write access for fdbbackup commands that only read the cluster file.
func fdbClusterReadOnlyBind(cfg *config.Config) string {
	return cfg.OpsFDBClusterDir + ":" + storeClusterMountPath + ":ro"
}

type coordinatorPortMissingError struct {
	Address string
}

func (failure coordinatorPortMissingError) Error() string {
	return fmt.Sprintf("coordinator %q does not specify a usable port", failure.Address)
}
