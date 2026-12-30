package testenv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"golang.org/x/sys/unix"
)

// ownerExited reports whether the test process that created a container or
// network has exited. It returns false for operator engines, missing owner
// labels, or owners it cannot check. It checks whether a different runner
// container is gone or stopped, or checks the process ID when the owner
// shares this process's host and runner. It cannot check another host's
// process ID or a Docker host's process ID from a container.
func ownerExited(
	ctx context.Context,
	cli *client.Client,
	self processOwner,
	labels map[string]string,
) (bool, error) {
	host, labeled := labels[hostLabel]
	process, numbered := labeledProcess(labels)
	if !labeled || !numbered || labels[operatorLabel] == trueValue {
		return false, nil
	}

	runner := labels[runnerLabel]
	switch {
	case runner != "" && runner != self.runner:
		return runnerStopped(ctx, cli, runner)
	case runner == self.runner && host == self.host:
		return !processRuns(process), nil
	default:
		return false, nil
	}
}

// labeledProcess returns the process ID from labels[processLabel]. It
// returns false if the label is missing or is not a number.
func labeledProcess(labels map[string]string) (int, bool) {
	process, err := strconv.Atoi(labels[processLabel])
	if err != nil {
		return 0, false
	}

	return process, true
}

// runnerStopped reports whether the container with ID runner is gone or
// stopped. A stopped container runs none of its processes.
func runnerStopped(ctx context.Context, cli *client.Client, runner string) (bool, error) {
	inspected, err := cli.ContainerInspect(ctx, runner, client.ContainerInspectOptions{Size: false})
	if cerrdefs.IsNotFound(err) {
		return true, nil
	}

	if err != nil {
		slog.ErrorContext(ctx, "testenv.sweep.inspect_failed", slog.String("err", err.Error()))

		return false, fmt.Errorf("inspect runner container %s: %w", runner, err)
	}

	state := inspected.Container.State

	return state != nil && !state.Running, nil
}

// processRuns reports whether process exists in this process's PID
// namespace. Signal 0 checks without sending a signal; EPERM means the
// process exists under another user.
func processRuns(process int) bool {
	err := unix.Kill(process, 0)

	return err == nil || errors.Is(err, unix.EPERM)
}
