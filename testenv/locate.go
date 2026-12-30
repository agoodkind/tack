package testenv

import (
	"context"
	"slices"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) inspect(
	ctx context.Context,
	identifier string,
) (container.InspectResponse, error) {
	result, err := macObserve(
		ctx,
		func(observation context.Context) (client.ContainerInspectResult, error) {
			return execution.defaultClient.ContainerInspect(
				observation,
				identifier,
				client.ContainerInspectOptions{},
			)
		},
	)
	if err != nil {
		if errdefs.IsNotFound(err) {
			return container.InspectResponse{}, err
		}

		return container.InspectResponse{}, macRunnerFailure("inspect runner "+identifier, err)
	}

	return result.Container, nil
}

func (execution *macRunnerExecution) recoverContainer(ctx context.Context) error {
	listed, err := macObserve(
		ctx,
		func(observation context.Context) (client.ContainerListResult, error) {
			return execution.defaultClient.ContainerList(
				observation,
				client.ContainerListOptions{
					All:     true,
					Filters: client.Filters{}.Add("name", execution.name),
				},
			)
		},
	)
	if err != nil {
		execution.unknownResources = append(
			execution.unknownResources,
			"container name "+execution.name,
		)

		return macRunnerFailure("recover partial runner creation", err)
	}

	var matches []string

	for _, item := range listed.Items {
		if !slices.Contains(item.Names, "/"+execution.name) {
			continue
		}

		if item.Labels[macRunnerLabel] == execution.name &&
			item.Labels[macRunnerProjectLabel] == execution.prepared.project.Name &&
			!execution.baseline.Containers[item.ID] {
			matches = append(matches, item.ID)
		} else {
			execution.unknownResources = append(execution.unknownResources, "container "+item.ID)
		}
	}

	if len(matches) > 1 {
		execution.unknownResources = append(execution.unknownResources, matches...)

		return errMultipleContainersMatchPartialRunnerOwnership
	}

	if len(matches) == 1 {
		execution.recordCreatedRunner(matches[0])
	}

	if len(execution.unknownResources) != 0 {
		return errPartialRunnerCreationFoundResourcesWithoutExact
	}

	return nil
}

const maxCreationAttempts = 5
