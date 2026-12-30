package testenv

import (
	"context"
	"fmt"
	"maps"

	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) prepareNetwork(ctx context.Context) error {
	configuration, present := execution.prepared.project.Networks["default"]
	_, serviceUsesDefault := execution.prepared.service.Networks["default"]
	if !present || configuration.Name == "" || len(execution.prepared.service.Networks) != 1 ||
		!serviceUsesDefault {
		return errTestsServiceMustUseOnlyTheLoadedProjectSDefault
	}

	listed, err := execution.networksByName(ctx, configuration.Name)
	if err != nil {
		return macRunnerFailure("find default network "+configuration.Name, err)
	}

	for _, item := range listed.Items {
		if item.Name != configuration.Name {
			continue
		}

		if execution.networkID != "" {
			return fixtureFailure(
				ctx,
				"prepareNetwork",
				fmt.Errorf("%w %s", errMultipleDefaultNetworksMatch, configuration.Name),
			)
		}

		if !execution.baseline.Networks[item.ID] {
			return fixtureFailure(
				ctx,
				"prepareNetwork",
				fmt.Errorf("default network %s %w", item.ID, errAppearedAfterBaseline),
			)
		}

		execution.networkID = item.ID
	}

	if execution.networkID != "" {
		return nil
	}

	if configuration.External {
		return fixtureFailure(
			ctx,
			"prepareNetwork",
			fmt.Errorf(
				"%w %s does not exist",
				errRequiredExternalDefaultNetwork,
				configuration.Name,
			),
		)
	}

	labels := maps.Clone(configuration.Labels)
	if labels == nil {
		labels = make(map[string]string)
	}

	labels[macRunnerProjectLabel] = execution.prepared.project.Name
	labels["com.docker.compose.network"] = "default"
	labels[macRunnerLabel] = execution.name
	ipam, err := macRunnerIPAM(configuration.Ipam)
	if err != nil {
		return err
	}

	created, createErr := macObserve(
		ctx,
		func(observation context.Context) (client.NetworkCreateResult, error) {
			return execution.defaultClient.NetworkCreate(
				observation,
				configuration.Name,
				client.NetworkCreateOptions{
					Driver:     configuration.Driver,
					Options:    configuration.DriverOpts,
					Labels:     labels,
					EnableIPv4: configuration.EnableIPv4,
					EnableIPv6: configuration.EnableIPv6,
					Internal:   configuration.Internal,
					Attachable: configuration.Attachable,
					IPAM:       ipam,
				},
			)
		},
	)
	execution.operation("network create", created.ID, createErr)
	if createErr != nil {
		recoveryErr := execution.recoverNetwork(context.WithoutCancel(ctx), configuration.Name)

		return macRunnerErrors(
			"recover default network creation",
			macRunnerFailure("create default network "+configuration.Name, createErr),
			recoveryErr,
		)
	}

	execution.networkID, execution.networkCreated = created.ID, true

	return nil
}

func (execution *macRunnerExecution) recoverNetwork(ctx context.Context, name string) error {
	listed, err := execution.networksByName(ctx, name)
	if err != nil {
		execution.unknownResources = append(execution.unknownResources, "network name "+name)

		return macRunnerFailure("recover partial default network", err)
	}

	var matches []string

	for _, item := range listed.Items {
		if item.Name != name {
			continue
		}

		if item.Labels[macRunnerProjectLabel] == execution.prepared.project.Name &&
			item.Labels[macRunnerLabel] == execution.name &&
			!execution.baseline.Networks[item.ID] {
			matches = append(matches, item.ID)
		} else {
			execution.unknownResources = append(execution.unknownResources, "network "+item.ID)
		}
	}

	if len(matches) > 1 {
		execution.unknownResources = append(execution.unknownResources, matches...)

		return errMultipleNetworksMatchPartialDefaultNetworkOwnership
	}

	if len(matches) == 1 {
		execution.networkID, execution.networkCreated = matches[0], true
	}

	if len(execution.unknownResources) != 0 {
		return errPartialNetworkCreationFoundResourcesWithout
	}

	return nil
}

func (execution *macRunnerExecution) networksByName(
	ctx context.Context,
	name string,
) (client.NetworkListResult, error) {
	return macObserve(
		ctx,
		func(observation context.Context) (client.NetworkListResult, error) {
			return execution.defaultClient.NetworkList(
				observation,
				client.NetworkListOptions{Filters: client.Filters{}.Add("name", name)},
			)
		},
	)
}
