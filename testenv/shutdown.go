package testenv

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func (execution *macRunnerExecution) cleanup(ctx context.Context) error {
	var failures []error

	for _, id := range execution.createdIDs {
		failures = append(failures, execution.removeRunner(ctx, id))
	}

	for name := range execution.anonymousVolumes {
		failures = append(failures, execution.removeVolume(ctx, name))
	}

	if execution.networkCreated {
		failures = append(failures, execution.removeNetwork(ctx))
	}

	if execution.baselineReady {
		failures = append(failures, execution.verifyPreserved(ctx))
	}

	failures = append(failures, execution.verifyTemporaryVolumes())

	return macRunnerErrors("clean outer runner resources", failures...)
}

func (execution *macRunnerExecution) removeRunner(ctx context.Context, identifier string) error {
	if !slices.Contains(execution.createdIDs, identifier) {
		return fixtureFailure(
			ctx,
			"removeRunner",
			fmt.Errorf("%w %s", errRefuseUnrecordedRunner, identifier),
		)
	}

	inspection, err := execution.inspect(ctx, identifier)
	if errdefs.IsNotFound(err) {
		return execution.cleanupMissingRunner(ctx, identifier)
	}

	if err != nil {
		return err
	}

	if err := execution.owned(inspection); err != nil {
		return err
	}

	temporary, err := execution.recordTemporaryVolume(inspection)
	if err != nil {
		return err
	}

	stopErr := execution.stopRunner(ctx, inspection)
	_, removeErr := macObserve(
		ctx,
		func(observation context.Context) (client.ContainerRemoveResult, error) {
			return execution.defaultClient.ContainerRemove(
				observation,
				identifier,
				client.ContainerRemoveOptions{Force: true},
			)
		},
	)
	execution.operation("container remove", identifier, removeErr)
	if removeErr != nil {
		return macRunnerErrors(
			"remove owned runner",
			stopErr,
			macRunnerFailure("remove owned runner "+identifier, removeErr),
		)
	}

	_, err = execution.inspect(ctx, identifier)
	if !errdefs.IsNotFound(err) {
		if err == nil {
			err = errContainerStillExists
		}

		return macRunnerErrors(
			"verify removed runner",
			stopErr,
			macRunnerFailure("verify runner "+identifier+" absence", err),
		)
	}

	return macRunnerErrors(
		"remove runner temporary volume",
		stopErr,
		execution.removeVolume(ctx, temporary),
	)
}

func (execution *macRunnerExecution) runnerTemporaryVolume(
	inspection container.InspectResponse,
) (string, error) {
	var name string

	for _, point := range inspection.Mounts {
		if point.Destination != runnerTemporaryPath {
			continue
		}

		if name != "" {
			return "", errRunnerInspectionRepeatsTheTemporaryMount
		}

		if err := execution.temporaryVolume(point); err != nil {
			return "", err
		}

		if !macRunnerAnonymousMount(inspection, point) {
			return "", errRunnerTemporaryMountLacksAnonymousVolumeProof
		}

		name = point.Name
	}

	if name == "" {
		return "", errRunnerInspectionDidNotReportItsTemporaryVolume
	}

	return name, nil
}

func (execution *macRunnerExecution) stopRunner(
	ctx context.Context,
	inspection container.InspectResponse,
) error {
	if inspection.State == nil {
		return fixtureFailure(
			ctx,
			"stopRunner",
			fmt.Errorf("runner %s %w", inspection.ID, errDidNotReportState),
		)
	}

	if !inspection.State.Running {
		return nil
	}

	grace := execution.prepared.stopGrace()
	seconds := int(grace / time.Second)
	stopping, cancel := context.WithTimeout(ctx, grace+macRunnerObservation)
	defer cancel()
	_, stopErr := execution.rawClient.ContainerStop(
		stopping,
		inspection.ID,
		client.ContainerStopOptions{Timeout: &seconds},
	)
	execution.operation("container stop", inspection.ID, stopErr)
	final, inspectErr := execution.inspect(ctx, inspection.ID)
	if inspectErr != nil {
		return macRunnerErrors("inspect stopped runner", stopErr, inspectErr)
	}

	if final.State == nil || final.State.Running {
		return macRunnerErrors(
			"stop runner",
			stopErr,
			fmt.Errorf("%w %s did not stop within %s", errRunner, inspection.ID, grace),
		)
	}

	if stopErr != nil {
		return macRunnerFailure("stop runner "+inspection.ID, stopErr)
	}

	return nil
}
