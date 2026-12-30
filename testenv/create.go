package testenv

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

var errMacRunnerSocketRewrite = errors.New(
	"local Docker Desktop rewrote the approved socket source",
)

func (execution *macRunnerExecution) request() client.ContainerCreateOptions {
	service := execution.prepared.service

	environment := make([]string, 0, len(service.Environment))
	for name, value := range service.Environment {
		environment = append(environment, name+"="+*value)
	}

	slices.Sort(environment)

	mounts := make([]mount.Mount, 0, len(service.Volumes))
	for _, volume := range service.Volumes {
		mounts = append(
			mounts,
			mount.Mount{
				Type:   mount.Type(volume.Type),
				Source: volume.Source,
				Target: volume.Target,
			},
		)
	}

	return client.ContainerCreateOptions{
		Name: execution.name,
		Config: &container.Config{
			Image:        service.Image,
			Entrypoint:   slices.Clone([]string(service.Entrypoint)),
			Cmd:          slices.Clone([]string(service.Command)),
			WorkingDir:   service.WorkingDir,
			Env:          environment,
			Labels:       maps.Clone(execution.labels),
			AttachStdout: true,
			AttachStderr: true,
			StopTimeout:  execution.prepared.stopTimeout(),
		},
		HostConfig: &container.HostConfig{
			Mounts:      mounts,
			NetworkMode: container.NetworkMode(execution.prepared.project.Networks["default"].Name),
		},
		NetworkingConfig: &network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{
				execution.prepared.project.Networks["default"].Name: {
					NetworkID: execution.networkID,
				},
			},
		},
	}
}

func (execution *macRunnerExecution) create(ctx context.Context) error {
	request := execution.request()
	writeMacRunnerJSON(execution, "runner-request.json", request)
	writeMacRunnerJSON(execution, "refused-runners.json", execution.refused)

	for attempt := 1; attempt <= maxCreationAttempts; attempt++ {
		created, err := macObserve(
			ctx,
			func(observation context.Context) (client.ContainerCreateResult, error) {
				return execution.defaultClient.ContainerCreate(observation, request)
			},
		)
		execution.operation("container create", created.ID, err)
		if err != nil {
			recoveryErr := execution.recoverContainer(context.WithoutCancel(ctx))

			return macRunnerErrors(
				"recover runner creation",
				macRunnerFailure(fmt.Sprintf("create runner attempt %d", attempt), err),
				recoveryErr,
			)
		}

		execution.recordCreatedRunner(created.ID)
		inspection, err := execution.inspect(ctx, created.ID)
		if err != nil {
			return err
		}

		_, err = execution.recordTemporaryVolume(inspection)
		if err == nil {
			err = execution.verify(inspection)
		}

		if err == nil {
			err = execution.admitRunner(ctx, inspection)
		}

		if err == nil {
			execution.acceptedID = created.ID
			writeMacRunnerJSON(execution, "outer-created.json", inspection)
			execution.write("outer-id.txt", created.ID+"\n")
			writeMacRunnerJSON(
				execution,
				"runner-create-summary.json",
				macRunnerCreateSummary{
					Attempts:       attempt,
					AcceptedID:     created.ID,
					SocketRefusals: len(execution.refused),
				},
			)

			return macRunnerErrors("record accepted runner", execution.evidenceErrors...)
		}

		refusal := macRunnerRefusal{
			ID:         created.ID,
			Attempt:    attempt,
			Reason:     err.Error(),
			Inspection: inspection,
		}
		execution.refused = append(execution.refused, refusal)
		writeMacRunnerJSON(execution, "refusal-"+strconv.Itoa(attempt)+".json", refusal)
		writeMacRunnerJSON(execution, "refused-runners.json", execution.refused)
		writeMacRunnerJSON(
			execution,
			"runner-create-summary.json",
			macRunnerCreateSummary{
				Attempts:       attempt,
				AcceptedID:     "",
				SocketRefusals: len(execution.refused),
			},
		)
		if !errors.Is(err, errMacRunnerSocketRewrite) {
			return err
		}

		if cleanupErr := execution.removeRunner(ctx, created.ID); cleanupErr != nil {
			return macRunnerErrors("remove refused runner", err, cleanupErr)
		}

		if attempt == maxCreationAttempts {
			return macRunnerFailure("refuse runner after five socket rewrites", err)
		}
	}

	return errRunnerCreationDidNotProduceAnAcceptedContainer
}
