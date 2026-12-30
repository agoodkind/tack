package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// processLabel records the test process that created an engine container.
// The Mac runner attributes a fixed-name engine to its test process by
// this label and the engine's testenv.engine.started log line.
const processLabel = managedLabel + ".process"

// engineSpec defines one engine container.
type engineSpec struct {
	// kind identifies the engine in the container name.
	kind  string
	image string
	// platform pins the image variant; nil uses the daemon's variant.
	platform *ocispec.Platform
	cmd      []string
	env      []string
	// files maps container paths to contents. Startup writes these files
	// before starting an engine that requires configuration files.
	files map[string][]byte
	// entrypoint replaces the image's entrypoint when set.
	entrypoint []string
	// networkOf identifies the container that shares its network stack with
	// the engine. That container preserves the address after the engine stops.
	// An empty value joins the engines' network directly.
	networkOf string
	// name replaces the generated name for code that requires a fixed
	// container name. An empty value generates a process-specific name.
	name string
	// healthcheck specifies the container's health check; nil uses the
	// image's.
	healthcheck *container.HealthConfig
	// attachNetwork overrides the network the engine joins. An empty value
	// uses the engines' network.
	attachNetwork string
	// ipv4Address fixes the engine's address on its network. The daemon
	// allocates an address when this field contains the zero value.
	ipv4Address netip.Addr
	// extraHosts specifies name:address entries for the engine's /etc/hosts.
	extraHosts []string
	// privileged grants every device and capability to engines that run
	// their own container daemon.
	privileged bool
	// tmpfs maps memory file system paths to mount options.
	tmpfs map[string]string
}

// engine is a started engine container.
type engine struct {
	name    string
	address string
}

// startEngine pulls spec's image when absent, then creates and starts a
// container that belongs to this process alone and records it for Release.
func startEngine(ctx context.Context, cli *client.Client, spec engineSpec) (engine, error) {
	if err := ensureNetwork(ctx, cli); err != nil {
		return engine{}, err
	}

	if err := joinNetworkWhenContainerized(ctx, cli); err != nil {
		return engine{}, err
	}

	if err := ensureImage(ctx, cli, spec); err != nil {
		return engine{}, err
	}

	name, err := engineName(ctx, spec)
	if err != nil {
		return engine{}, err
	}

	owner, err := prepareCreate(ctx, cli)
	if err != nil {
		return engine{}, err
	}

	hostConfig, networking := engineNetworking(spec)
	_, err = cli.ContainerCreate(
		ctx,
		client.ContainerCreateOptions{
			Config: &container.Config{
				Image:       spec.image,
				Hostname:    spec.name,
				Entrypoint:  spec.entrypoint,
				Cmd:         spec.cmd,
				Env:         spec.env,
				Healthcheck: spec.healthcheck,
				Labels:      isolationLabels(ownerLabels(owner)),
			},
			HostConfig:       hostConfig,
			NetworkingConfig: networking,
			Platform:         spec.platform,
			Name:             name,
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.engine.create_failed", slog.String("err", err.Error()))

		return engine{}, fmt.Errorf("create container %s from %s: %w", name, spec.image, err)
	}

	own(name)

	for path, contents := range spec.files {
		if err := writeContainerFile(ctx, cli, name, path, contents); err != nil {
			return engine{}, err
		}
	}

	if _, err := cli.ContainerStart(ctx, name, client.ContainerStartOptions{}); err != nil {
		slog.ErrorContext(ctx, "testenv.engine.start_failed", slog.String("err", err.Error()))

		return engine{}, fmt.Errorf("start container %s: %w", name, err)
	}

	address, err := containerAddressOn(ctx, cli, name, engineNetwork(spec))
	if err != nil {
		return engine{}, engineStartFailure(ctx, cli, name, err)
	}

	slog.InfoContext(
		ctx,
		"testenv.engine.started",
		slog.String("container", name),
		slog.String("image", spec.image),
	)

	return engine{name: name, address: address}, nil
}
