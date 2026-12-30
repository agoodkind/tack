package testenv

import (
	"context"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) inventoryFixtureContainers(
	ctx context.Context,
	containerCreates map[string]bool,
	logs map[string]bool,
) error {
	var failures []error
	containers, err := macObserve(
		ctx,
		func(observation context.Context) (client.ContainerListResult, error) {
			return execution.defaultClient.ContainerList(
				observation,
				client.ContainerListOptions{All: true},
			)
		},
	)
	if err != nil {
		return macRunnerFailure("inventory inner containers", err)
	}

	for _, item := range containers.Items {
		if execution.baseline.Containers[item.ID] || item.Labels[managedLabel] != trueValue {
			continue
		}

		inspection, inspectErr := execution.inspect(ctx, item.ID)
		if errdefs.IsNotFound(inspectErr) {
			continue
		}

		if inspectErr != nil {
			failures = append(failures, inspectErr)

			continue
		}

		execution.attributeContainer(
			inspection,
			containerCreates[item.ID],
			logs[strings.TrimPrefix(inspection.Name, "/")],
		)
	}

	return macRunnerErrors("inventory inner containers", failures...)
}

func (execution *macRunnerExecution) inventoryFixtureNetworks(ctx context.Context) error {
	var failures []error
	networks, err := macObserve(
		ctx,
		func(observation context.Context) (client.NetworkListResult, error) {
			return execution.defaultClient.NetworkList(observation, client.NetworkListOptions{})
		},
	)
	if err != nil {
		return macRunnerFailure("inventory inner networks", err)
	}

	for _, item := range networks.Items {
		if execution.baseline.Networks[item.ID] || item.Labels[managedLabel] != trueValue {
			continue
		}

		inspection, inspectErr := execution.inspectNetwork(ctx, item.ID)
		if errdefs.IsNotFound(inspectErr) {
			continue
		}

		if inspectErr != nil {
			failures = append(failures, inspectErr)

			continue
		}

		execution.attributeNetwork(inspection.Network, false)
	}

	return macRunnerErrors("inventory inner networks", failures...)
}

func (execution *macRunnerExecution) attributeNetwork(inspection network.Inspect, created bool) {
	if execution.baseline.Networks[inspection.ID] || inspection.ID == execution.networkID {
		return
	}

	if inspection.Name == networkName && !execution.fixtureOwner(inspection.Labels) {
		return
	}

	if !execution.candidateFixture("network", inspection.ID, inspection.Labels) {
		return
	}

	if !execution.fixtureOwner(inspection.Labels) {
		execution.preserveFixture(
			"network",
			inspection.ID,
			"managed network lacks exact invocation attribution",
			true,
		)

		return
	}

	previous := execution.fixtures.Networks[inspection.ID]
	execution.fixtures.Networks[inspection.ID] = macRunnerFixture{
		ID:     inspection.ID,
		Name:   inspection.Name,
		Labels: inspection.Labels,
		Proof:  "owner labels",
		CreateObserved: created ||
			previous.CreateObserved,
		Absent:      previous.Absent,
		LogObserved: false,
		Volumes:     nil,
	}
}
