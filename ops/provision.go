package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"goodkind.io/tack/core/config"
)

// fdbAvailableMarker is the substring fdbcli prints for a configured, healthy
// database. Its absence means the cluster has never been configured.
const fdbAvailableMarker = "The database is available"

// These constants identify the observed states of the provision steps.
const (
	provisionFDBAlreadyConfigured = "already_configured"
	provisionFDBConfigured        = "configured"
	provisionSeedCompleted        = "seeded"
	provisionSeedDeferred         = "deferred"
)

// provisionFDB configures a fresh FoundationDB cluster exactly once and
// returns its observed state. It uses `fdbcli status minimal` to detect a
// configured cluster and leaves that cluster unchanged. Destructive
// initialization requires explicit approval.
//
// The command runs fdbcli in a one-shot container against this guest's
// cluster file. It does not require a local store container. Data guests run
// the store processes, and the cluster file specifies their addresses
// (TACK-408).
//
// TACK_OPS_FDB_REDUNDANCY_MODE specifies replication. Configuration fails if
// the live processes cannot satisfy that mode. Provisioning permits repeated
// runs after the required processes start.
func provisionFDB(
	ctx context.Context,
	cli *client.Client,
	cfg *config.Config,
	allowFDBInit bool,
) (string, error) {
	mode := cfg.OpsFDBRedundancyMode
	if err := validateRedundancyMode(mode); err != nil {
		slog.ErrorContext(ctx, "provision.fdb.redundancy_rejected", slog.String("err", err.Error()))

		return "", fmt.Errorf("provision fdb redundancy: %w", err)
	}

	// fdbcli reports an unconfigured cluster with a nonzero exit code.
	// Only a failure to run the container counts as an error here.
	status, _, err := readStoreCLI(ctx, cli, cfg, "status minimal")
	if err != nil {
		slog.ErrorContext(ctx, "provision.fdb.status_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("provision fdb status: %w", err)
	}

	if strings.Contains(status, fdbAvailableMarker) {
		slog.InfoContext(ctx, "provision.fdb.already_configured")

		return provisionFDBAlreadyConfigured, nil
	}

	if !allowFDBInit {
		unconfigured := errProvisionFdbIsNotConfiguredAndAllowFdbInitWas
		slog.ErrorContext(
			ctx,
			"provision.fdb.unconfigured_no_optin",
			slog.String("err", unconfigured.Error()),
		)

		return "", unconfigured
	}

	slog.WarnContext(ctx, "provision.fdb.configuring_new", slog.String("redundancy", mode))
	out, err := runStoreCLIWith(ctx, cli, cfg, "configure new "+mode+" "+storeStorageEngine)
	if err != nil {
		slog.ErrorContext(ctx, "provision.fdb.configure_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("provision fdb configure: %w", err)
	}

	slog.InfoContext(ctx, "provision.fdb.configured", slog.String("out", out))

	return provisionFDBConfigured, nil
}

// provisionSeed runs tack-ops on a Docker bridge network where it can
// resolve FoundationDB coordinator names.
func provisionSeed(ctx context.Context, cli *client.Client, cfg *config.Config) (string, error) {
	app, err := cli.ContainerInspect(ctx, cfg.OpsAppContainer, client.ContainerInspectOptions{})
	if err != nil {
		if !errdefs.IsNotFound(err) {
			slog.ErrorContext(ctx, "provision.seed.inspect_failed", slog.Any("err", err))

			return "", fmt.Errorf("inspect %s for seed: %w", cfg.OpsAppContainer, err)
		}

		slog.InfoContext(
			ctx,
			"provision.seed.deferred",
			slog.String("container", cfg.OpsAppContainer),
		)

		return provisionSeedDeferred, nil
	}

	options, err := seedOptions(cfg, app.Container.Mounts)
	if err != nil {
		return "", err
	}

	result, err := runOneShot(ctx, cli, slog.Default(), options)
	if err != nil {
		return "", fmt.Errorf("run seed in %s: %w", options.Image, err)
	}

	if result.ExitCode != 0 {
		return "", &opsError{
			message: fmt.Sprintf("provision seed: %s exited %d", options.Image, result.ExitCode),
		}
	}

	slog.InfoContext(ctx, "provision.seed.completed")

	return provisionSeedCompleted, nil
}

const seedCommand = "seed"
