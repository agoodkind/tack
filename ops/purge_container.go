package ops

import (
	"context"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// removeContainerForce removes a container and its anonymous volumes during
// deferred cleanup. The foundationdb image declares volumes that
// guest pruning does not remove (TACK-498). This does not remove named volumes.
func removeContainerForce(ctx context.Context, cli *client.Client, name string) {
	_, _ = cli.ContainerRemove(
		ctx,
		name,
		client.ContainerRemoveOptions{Force: true, RemoveVolumes: true},
	)
}

// netMode constructs a NetworkingConfig for the specified Docker network.
func netMode(networkName string) *network.NetworkingConfig {
	if networkName == "" {
		return nil
	}

	return &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{
			networkName: {},
		},
	}
}
