package testenv

import (
	"context"
	"fmt"
	"log/slog"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

const (
	// networkName identifies the bridge every engine joins. Test processes
	// connect to engine addresses directly from Linux hosts. Containerized
	// test processes join the network before connecting.
	networkName = "tack-testenv"
	// managedLabel marks the network and the containers this package owns, so
	// Down finds every engine whatever process started it.
	managedLabel = "io.goodkind.tack.testenv"
)

// dockerClient connects to the local daemon, pinned to the default socket
// so a DOCKER_HOST inherited from the environment never points a test at a
// remote daemon, and fails with a plain reason when it does not answer.
func dockerClient(ctx context.Context) (*client.Client, error) {
	cli, err := client.New(client.WithHost(client.DefaultDockerHost))
	if err != nil {
		slog.ErrorContext(ctx, "testenv.docker.connect_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("build a Docker client for %s: %w", client.DefaultDockerHost, err)
	}

	if _, err := cli.Ping(
		ctx,
		client.PingOptions{NegotiateAPIVersion: true, ForceNegotiate: false},
	); err != nil {
		_ = cli.Close()
		slog.ErrorContext(ctx, "testenv.docker.ping_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf(
			"the Docker daemon at %s did not answer, and store-backed tests need "+
				"it (start Docker, or run go test -short to skip them): %w",
			client.DefaultDockerHost,
			err,
		)
	}

	return cli, nil
}

// pingDocker is the provisioning step behind RequireDocker.
func pingDocker(ctx context.Context) (string, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	_ = cli.Close()

	return client.DefaultDockerHost, nil
}

// ensureNetwork creates the engines' bridge network unless it exists.
func ensureNetwork(ctx context.Context, cli *client.Client) error {
	if isolated() {
		return requireIsolatedNetwork(ctx, cli)
	}

	_, err := cli.NetworkInspect(
		ctx,
		networkName,
		client.NetworkInspectOptions{Scope: "", Verbose: false},
	)
	if err == nil {
		return nil
	}

	if !cerrdefs.IsNotFound(err) {
		slog.ErrorContext(ctx, "testenv.network.inspect_failed", slog.String("err", err.Error()))

		return fmt.Errorf("inspect network %s: %w", networkName, err)
	}

	// IPv4 only, whatever the daemon's default network options say: the
	// upstream images' entrypoints cannot announce an IPv6 address without
	// the production overlays, and these tests exercise the storage layer,
	// not the IPv6-only contract.
	enableIPv4, enableIPv6 := true, false
	_, err = cli.NetworkCreate(
		ctx,
		networkName,
		client.NetworkCreateOptions{
			Driver:     "bridge",
			EnableIPv4: &enableIPv4,
			EnableIPv6: &enableIPv6,
			Labels:     map[string]string{managedLabel: trueValue},
		},
	)
	if err != nil && !cerrdefs.IsConflict(err) && !cerrdefs.IsAlreadyExists(err) {
		slog.ErrorContext(ctx, "testenv.network.create_failed", slog.String("err", err.Error()))

		return fmt.Errorf("create network %s: %w", networkName, err)
	}

	return nil
}
