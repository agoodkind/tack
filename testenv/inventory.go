package testenv

import (
	"context"
	"fmt"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) attributeFixtures(ctx context.Context) error {
	if execution.acceptedID == "" {
		return nil
	}

	logs, logErr := execution.fixtureLogs()
	failures := []error{logErr, execution.observerError}
	creates := execution.eventSnapshot.copy()
	containerCreates := make(map[string]bool)

	for _, observed := range creates {
		if observed.Event.Type != events.ContainerEventType {
			continue
		}

		identifier := observed.Event.Actor.ID
		containerCreates[identifier] = true
		if macRunnerContainerID.MatchString(observed.Event.Actor.Attributes[runnerLabel]) &&
			observed.Event.Actor.Attributes[runnerLabel] != execution.acceptedID {
			execution.fixtures.OtherRunners["container:"+identifier] = observed.Event.Actor.Attributes[runnerLabel]
			execution.preserveFixture(
				"container",
				identifier,
				"create event proves another runner owns this resource",
				false,
			)

			continue
		}

		if observed.Container != nil {
			execution.attributeContainer(
				*observed.Container,
				true,
				logs[observed.Event.Actor.Attributes["name"]],
			)
		} else if !execution.baseline.Containers[identifier] && execution.candidateFixture(
			"container",
			identifier,
			observed.Event.Actor.Attributes,
		) {
			reason := "create inspection failed: " + observed.Error
			execution.preserveFixture("container", identifier, reason, true)
			failures = append(failures, fmt.Errorf("%w %s %s", errFixture, identifier, reason))
		}
	}

	failures = append(failures, execution.inventoryFixtureContainers(ctx, containerCreates, logs))
	execution.attributeDiskVolumes(creates)

	failures = append(failures, execution.inventoryFixtureDiskVolumes(ctx))
	for id, fixture := range execution.fixtures.Containers {
		if execution.diskHelper(fixture) {
			failures = append(failures, execution.inventoryDiskHelper(ctx, id))
		}
	}

	for _, observed := range creates {
		if observed.Network != nil {
			execution.attributeNetwork(*observed.Network, true)
		}
	}

	failures = append(failures, execution.inventoryFixtureNetworks(ctx))
	for _, item := range execution.fixtures.Preserved {
		if item.Incomplete {
			failures = append(
				failures,
				fmt.Errorf("%w %s %s: %s", errPreserve, item.Kind, item.ID, item.Reason),
			)
		}
	}

	return macRunnerErrors("attribute inner fixtures", failures...)
}

func (execution *macRunnerExecution) inventoryFixtureDiskVolumes(ctx context.Context) error {
	filters := client.Filters{}.Add(
		"label",
		managedLabel+"=true",
	).Add(
		"label",
		runnerLabel+"="+execution.acceptedID,
	)
	volumes, err := macObserve(
		ctx,
		func(observation context.Context) (client.VolumeListResult, error) {
			return execution.defaultClient.VolumeList(
				observation,
				client.VolumeListOptions{Filters: filters},
			)
		},
	)
	if err != nil {
		return macRunnerFailure("inventory runner disk volumes", err)
	}

	if len(volumes.Warnings) != 0 || len(volumes.Items) > macRunnerInspectionLimit {
		return macRunnerFailure(
			"validate runner volume inventory",
			fmt.Errorf(
				"%w %d entries: %v",
				errInventoryIsIncompleteOrExceeds,
				macRunnerInspectionLimit,
				volumes.Warnings,
			),
		)
	}

	var failures []error

	for _, item := range volumes.Items {
		if !strings.HasPrefix(item.Name, dataDiskPrefix) ||
			(!strings.HasSuffix(item.Name, "-image") && !strings.HasSuffix(item.Name, "-data")) ||
			execution.baseline.Volumes[item.Name] ||
			execution.cacheVolumes[item.Name] {
			continue
		}

		inspection, inspectErr := execution.inspectVolume(ctx, item.Name)
		if errdefs.IsNotFound(inspectErr) {
			continue
		}

		if inspectErr != nil {
			execution.fixtures.Volumes[item.Name] = false
			execution.preserveFixture(
				"volume",
				item.Name,
				"disk volume inspection failed: "+inspectErr.Error(),
				true,
			)
			failures = append(
				failures,
				macRunnerFailure("inspect runner disk volume "+item.Name, inspectErr),
			)

			continue
		}

		volume := inspection.Volume
		if volume.Name != item.Name || !execution.fixtureOwner(volume.Labels) {
			execution.fixtures.Volumes[item.Name] = false
			execution.preserveFixture("volume", item.Name, "disk volume ownership changed", true)

			continue
		}

		if _, recorded := execution.fixtures.NamedVolumes[item.Name]; recorded {
			if verifyErr := execution.verifyDiskVolume(ctx, item.Name); verifyErr != nil {
				execution.fixtures.Volumes[item.Name] = false
				execution.preserveFixture("volume", item.Name, verifyErr.Error(), true)
				failures = append(failures, verifyErr)

				continue
			}
		}

		if _, recorded := execution.fixtures.Volumes[item.Name]; !recorded {
			execution.fixtures.Volumes[item.Name] = false
			execution.preserveFixture(
				"volume",
				item.Name,
				"disk volume lacks matching helper ownership",
				true,
			)
		}

		var observed macRunnerObservedCreate
		observed.Volume = &volume
		execution.attributeDiskVolumes([]macRunnerObservedCreate{observed})
	}

	return macRunnerErrors("inventory runner disk volumes", failures...)
}
