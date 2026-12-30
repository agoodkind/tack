package testenv

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) cleanupFixtures(ctx context.Context) error {
	if execution.acceptedID == "" {
		return nil
	}

	if execution.terminal == nil || execution.terminal.State == nil ||
		execution.terminal.State.Running {
		return errPreserveInnerFixturesUntilTheOuterRunnerHas
	}

	var failures []error

	for name, proven := range execution.fixtures.Volumes {
		if proven {
			failures = append(failures, execution.fixtureVolumeConsumers(ctx, name, false))
		}
	}

	for id := range execution.fixtures.Containers {
		if execution.diskHelper(execution.fixtures.Containers[id]) {
			continue
		}

		failures = append(failures, execution.removeFixture(ctx, id))
	}

	for id, fixture := range execution.fixtures.Containers {
		if execution.diskHelper(fixture) {
			failures = append(failures, execution.cleanupDiskHelper(ctx, id))
		}
	}

	for id := range execution.fixtures.Networks {
		failures = append(failures, execution.removeFixtureNetwork(ctx, id))
	}

	for name, proven := range execution.fixtures.Volumes {
		if !proven || execution.fixtures.Preserved["volume:"+name].Incomplete {
			continue
		}

		if err := execution.fixtureVolumeConsumers(ctx, name, true); err != nil {
			failures = append(failures, err)

			continue
		}

		failures = append(failures, execution.removeVolume(ctx, name))
	}

	return macRunnerErrors("clean inner fixtures", failures...)
}

func (execution *macRunnerExecution) removeFixture(ctx context.Context, identifier string) error {
	fixture, recorded := execution.fixtures.Containers[identifier]
	if !recorded || execution.baseline.Containers[identifier] {
		return fixtureFailure(
			ctx,
			"removeFixture",
			fmt.Errorf("%w %s", errRefuseUnrecordedOrBaselineInnerFixture, identifier),
		)
	}

	inspection, err := execution.inspect(ctx, identifier)
	if errdefs.IsNotFound(err) {
		fixture.Absent = true
		execution.fixtures.Containers[identifier] = fixture

		return nil
	}

	if err != nil {
		return err
	}

	if inspection.Config == nil || inspection.ID != identifier ||
		strings.TrimPrefix(inspection.Name, "/") != fixture.Name ||
		!maps.Equal(inspection.Config.Labels, fixture.Labels) {
		return fixtureFailure(
			ctx,
			"removeFixture",
			fmt.Errorf("preserve inner fixture %s %w", identifier, errAfterOwnershipChanged),
		)
	}

	// Inventory every volume before removing the container.
	execution.attributeContainer(inspection, fixture.CreateObserved, fixture.LogObserved)
	_, err = macObserve(
		ctx,
		func(observation context.Context) (client.ContainerRemoveResult, error) {
			return execution.defaultClient.ContainerRemove(
				observation,
				identifier,
				client.ContainerRemoveOptions{Force: true},
			)
		},
	)
	execution.operation("fixture container remove", identifier, err)
	if err != nil {
		return macRunnerFailure("remove inner fixture "+identifier, err)
	}

	_, err = execution.inspect(ctx, identifier)
	if !errdefs.IsNotFound(err) {
		return macRunnerAbsence("inner fixture", identifier, err)
	}

	fixture = execution.fixtures.Containers[identifier]
	fixture.Absent = true
	execution.fixtures.Containers[identifier] = fixture

	return nil
}

func (execution *macRunnerExecution) fixtureVolumeConsumers(
	ctx context.Context,
	name string,
	requireEmpty bool,
) error {
	if execution.baseline.Volumes[name] || execution.cacheVolumes[name] ||
		!execution.fixtures.Volumes[name] {
		return fixtureFailure(
			ctx,
			"fixtureVolumeConsumers",
			fmt.Errorf("%w %s", errRefuseBaselineCacheOrUnprovenInnerVolume, name),
		)
	}

	if err := execution.verifyDiskVolume(ctx, name); err != nil {
		execution.preserveFixture("volume", name, err.Error(), true)

		return err
	}

	consumers, err := macObserve(
		ctx,
		func(observation context.Context) (client.ContainerListResult, error) {
			return execution.defaultClient.ContainerList(
				observation,
				client.ContainerListOptions{
					All:     true,
					Filters: client.Filters{}.Add("volume", name),
				},
			)
		},
	)
	if err != nil {
		return macRunnerFailure("inspect inner volume consumers "+name, err)
	}

	for _, consumer := range consumers.Items {
		_, owned := execution.fixtures.Containers[consumer.ID]
		if !owned || requireEmpty {
			reason := fmt.Sprintf("current consumer %s prevents exclusive cleanup", consumer.ID)
			execution.preserveFixture("volume", name, reason, true)

			return fixtureFailure(
				ctx,
				"fixtureVolumeConsumers",
				fmt.Errorf("%w %s: %s", errPreserveInnerVolume, name, reason),
			)
		}

		inspection, err := execution.inspect(ctx, consumer.ID)
		if err != nil {
			return err
		}

		if inspection.Config == nil ||
			!maps.Equal(
				inspection.Config.Labels,
				execution.fixtures.Containers[consumer.ID].Labels,
			) {
			execution.preserveFixture("volume", name, "consumer ownership changed", true)

			return fixtureFailure(
				ctx,
				"fixtureVolumeConsumers",
				fmt.Errorf("preserve inner volume %s %w", name, errAfterConsumerOwnershipChanged),
			)
		}
	}

	return nil
}
