package testenv

import (
	"context"

	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) inspectVolume(
	ctx context.Context,
	name string,
) (client.VolumeInspectResult, error) {
	return macObserve(
		ctx,
		func(observation context.Context) (client.VolumeInspectResult, error) {
			return execution.defaultClient.VolumeInspect(
				observation,
				name,
				client.VolumeInspectOptions{},
			)
		},
	)
}

func (execution *macRunnerExecution) inspectNetwork(
	ctx context.Context,
	networkID string,
) (client.NetworkInspectResult, error) {
	return macObserve(
		ctx,
		func(observation context.Context) (client.NetworkInspectResult, error) {
			return execution.defaultClient.NetworkInspect(
				observation,
				networkID,
				client.NetworkInspectOptions{},
			)
		},
	)
}
