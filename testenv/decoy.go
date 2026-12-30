package testenv

import (
	"context"
	"fmt"
	"log/slog"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// CreateStoppedRunDecoy creates a container that is not running. It has
// this process's run, runner, and host labels and the Compose project
// labels of the isolated run, and [Release] or the project cleanup removes
// it. Its process label is a process that does not exist. A startup sweep
// in this runner container classifies the decoy as left by an exited
// process, and the function fails when [ownerExited] does not classify it
// that way. A sweep in another runner container sees that this runner
// still runs and keeps the decoy. The function creates the decoy before
// the first startup check of this process. A startup check that sweeps
// removes the decoy. The decoy uses the image of the container that runs
// this process and never starts.
//
// The stopped container lets cleanup tests distinguish another run.
//
//	State: exited
func CreateStoppedRunDecoy(ctx context.Context) (string, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	runner, err := selfContainer(ctx, cli)
	if err != nil {
		return "", err
	}

	if runner == "" {
		return "", errADecoyNeedsTheImageOfTheRunnerContainerAndThis
	}

	self, err := cli.ContainerInspect(ctx, runner, client.ContainerInspectOptions{Size: false})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.decoy.runner_inspect_failed",
			slog.String("container", runner),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("inspect runner container %s: %w", runner, err)
	}

	name, err := generatedEngineName(ctx, "decoy")
	if err != nil {
		return "", err
	}

	owner, err := currentOwner(ctx, cli)
	if err != nil {
		return "", err
	}

	labels := isolationLabels(ownerLabels(owner))
	labels[processLabel] = decoyNeverProcess
	exited, err := ownerExited(ctx, cli, owner, labels)
	if err != nil {
		return "", err
	}

	if !exited {
		return "", fmt.Errorf(
			"process %s %w",
			decoyNeverProcess,
			errRunsInThisContainerAndADecoyNeedsAProcessThat,
		)
	}

	_, err = cli.ContainerCreate(
		ctx,
		client.ContainerCreateOptions{
			Config: &container.Config{Image: self.Container.Config.Image, Labels: labels},
			Name:   name,
		},
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.decoy.create_failed",
			slog.String("container", name),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("create decoy container %s: %w", name, err)
	}

	return name, nil
}

// StoppedRunDecoyExists reports whether the decoy container still exists.
//
// Use the result to check cleanup isolation.
//
//	Missing container -> false
func StoppedRunDecoyExists(ctx context.Context, name string) (bool, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return false, err
	}

	defer func() { _ = cli.Close() }()
	_, err = cli.ContainerInspect(ctx, name, client.ContainerInspectOptions{Size: false})
	if cerrdefs.IsNotFound(err) {
		return false, nil
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.decoy.inspect_failed",
			slog.String("container", name),
			slog.String("err", err.Error()),
		)

		return false, fmt.Errorf("inspect decoy container %s: %w", name, err)
	}

	return true, nil
}

// RemoveStoppedRunDecoy removes the decoy container. A container already
// gone counts as removed.
//
// Remove the decoy after the isolation check finishes.
//
//	Effect: Docker removes the decoy container.
func RemoveStoppedRunDecoy(ctx context.Context, name string) error {
	return removeContainers(ctx, []string{name})
}
