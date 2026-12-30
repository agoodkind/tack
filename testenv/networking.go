package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// joinNetworkWhenContainerized attaches the container this process runs in
// to the engines' network, so engine addresses on that network are
// reachable.
func joinNetworkWhenContainerized(ctx context.Context, cli *client.Client) error {
	_, err := joinWhenContainerized(ctx, cli, activeNetwork())

	return err
}

// joinWhenContainerized attaches the container this process runs in to
// target and returns that container's ID. Docker sets a container's
// hostname to its ID. When no container on this daemon has this process's
// hostname, the process runs on the host, and the function returns an
// empty ID.
func joinWhenContainerized(ctx context.Context, cli *client.Client, target string) (string, error) {
	hostname, err := os.Hostname()
	if err != nil {
		slog.ErrorContext(ctx, "testenv.hostname_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("read this host's name: %w", err)
	}

	self, err := cli.ContainerInspect(ctx, hostname, client.ContainerInspectOptions{Size: false})
	if cerrdefs.IsNotFound(err) {
		return "", nil
	}

	if err != nil {
		slog.ErrorContext(ctx, "testenv.self.inspect_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("inspect container %s: %w", hostname, err)
	}

	if self.Container.Config == nil || self.Container.Config.Hostname != hostname {
		return "", nil
	}

	if attachedTo(self.Container, target) {
		return self.Container.ID, nil
	}

	_, err = cli.NetworkConnect(
		ctx,
		target,
		client.NetworkConnectOptions{
			Container:      self.Container.ID,
			EndpointConfig: &network.EndpointSettings{},
		},
	)
	if err == nil {
		return self.Container.ID, nil
	}

	// Another test binary in this container may have joined first.
	again, inspectErr := cli.ContainerInspect(
		ctx,
		hostname,
		client.ContainerInspectOptions{Size: false},
	)
	if inspectErr == nil && attachedTo(again.Container, target) {
		return self.Container.ID, nil
	}

	slog.ErrorContext(ctx, "testenv.self.join_failed", slog.String("err", err.Error()))

	return "", fmt.Errorf("attach container %s to network %s: %w", hostname, target, err)
}

// attachedTo reports whether a container is attached to target.
func attachedTo(inspected container.InspectResponse, target string) bool {
	if inspected.NetworkSettings == nil {
		return false
	}

	_, attached := inspected.NetworkSettings.Networks[target]

	return attached
}

// addressOn returns a container's IP address on target.
func addressOn(inspected container.InspectResponse, target string) (string, error) {
	if !attachedTo(inspected, target) {
		return "", fixtureInputFailure(
			"addressOn",
			fmt.Errorf("%w %s is not attached to network %s", errContainer, inspected.Name, target),
		)
	}

	address := inspected.NetworkSettings.Networks[target].IPAddress
	if !address.IsValid() {
		return "", fixtureInputFailure(
			"addressOn",
			fmt.Errorf("%w %s has no address on network %s", errContainer, inspected.Name, target),
		)
	}

	return address.String(), nil
}

// containerAddress returns a container's IP address on the engines'
// network.
func containerAddress(
	ctx context.Context,
	cli *client.Client,
	containerName string,
) (string, error) {
	return containerAddressOn(ctx, cli, containerName, activeNetwork())
}

// containerAddressOn returns a container's IP address on target. For a
// container that shares another container's network stack, it reads the
// address of that other container.
func containerAddressOn(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	target string,
) (string, error) {
	inspected, err := cli.ContainerInspect(
		ctx,
		containerName,
		client.ContainerInspectOptions{Size: false},
	)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.engine.inspect_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("inspect container %s: %w", containerName, err)
	}

	hostConfig := inspected.Container.HostConfig
	if hostConfig != nil && hostConfig.NetworkMode.IsContainer() {
		return containerAddressOn(ctx, cli, hostConfig.NetworkMode.ConnectedContainer(), target)
	}

	return addressOn(inspected.Container, target)
}
