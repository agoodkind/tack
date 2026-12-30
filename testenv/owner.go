package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/moby/moby/client"
)

const (
	// runLabel stores an identifier unique to the creating process. Release
	// removes every container and network with this value, including
	// containers that a failed or canceled Docker call created before this
	// process recorded them.
	runLabel = managedLabel + ".run"
	// hostLabel records the host name of the creating process.
	hostLabel = managedLabel + ".host"
	// runnerLabel records the container ID of the creating process's runner.
	// Its value is empty when the process runs on the Docker host.
	runnerLabel = managedLabel + ".runner"
	// operatorLabel marks an engine that cmd/testenv started for an operator.
	// Test processes keep it after the tool exits; testenv down removes it.
	operatorLabel = managedLabel + ".operator"
)

// processOwner records the identity of the process that creates engines,
// as its owner labels record it.
type processOwner struct {
	run    string
	host   string
	runner string
	native bool
	// operator is true when this process is not a test binary, such as
	// cmd/testenv. ownerLabels then adds the operator label to its engines.
	// prepareCreate skips test binary preparation for this process.
	operator bool
}

var (
	// ownerState stores this process's identity after the first lookup.
	ownerState struct {
		sync.Mutex

		owner processOwner
	}
	// testProcessPrepared runs preparation once per test binary.
	testProcessPrepared sync.Once
	// errWatcherStart stores the error from testProcessPrepared when it fails
	// to start the run watcher.
	errWatcherStart error
)

// currentOwner looks up this process's identity on the first call and
// returns the same identity on later calls.
func currentOwner(ctx context.Context, cli *client.Client) (processOwner, error) {
	ownerState.Lock()
	defer ownerState.Unlock()
	if ownerState.owner.run != "" {
		return ownerState.owner, nil
	}

	run, err := randomHex(ctx, runIDBytes)
	if err != nil {
		return processOwner{}, err
	}

	host, err := os.Hostname()
	if err != nil {
		slog.ErrorContext(ctx, "testenv.hostname_failed", slog.String("err", err.Error()))

		return processOwner{}, fmt.Errorf("read this host's name: %w", err)
	}

	runner, err := selfContainer(ctx, cli)
	if err != nil {
		return processOwner{}, err
	}

	native, err := verifiedNativeMacRunner(ctx, cli, runner, host)
	if err != nil {
		return processOwner{}, err
	}

	ownerState.owner = processOwner{
		run:      run,
		host:     host,
		runner:   runner,
		native:   native,
		operator: !testing.Testing(),
	}

	return ownerState.owner, nil
}

// knownOwner returns this process's identity and whether an earlier call
// looked it up. A false result means this process has not created a
// container or network.
func knownOwner() (processOwner, bool) {
	ownerState.Lock()
	defer ownerState.Unlock()

	return ownerState.owner, ownerState.owner.run != ""
}

// prepareCreate returns the identity of this process before each testenv
// function creates a container or network. In a test binary, the first
// call installs a handler that removes this process's engines on SIGINT or
// SIGTERM. Outside a verified native Mac runner, the first call also
// starts a watcher process. The watcher removes this process's engines
// when this process ends. It also removes containers and networks of test
// processes that have exited. The native Mac runner records final logs and
// removes its own resources.
func prepareCreate(ctx context.Context, cli *client.Client) (processOwner, error) {
	owner, err := currentOwner(ctx, cli)
	if err != nil {
		return processOwner{}, err
	}

	if !owner.operator {
		testProcessPrepared.Do(func() {
			releaseOnSignal(ctx)
			if !owner.native {
				errWatcherStart = startRunWatcher(ctx, owner.run)
			}

			if !owner.native && !isolated() {
				_, _ = removeEngines(ctx, cli, owner, ownerExited)
			}
		})
		if errWatcherStart != nil {
			return processOwner{}, errWatcherStart
		}
	}

	return owner, nil
}

// ownerLabels returns the labels for a container or network that owner
// creates. It adds the operator label when owner.operator is true.
func ownerLabels(owner processOwner) map[string]string {
	labels := map[string]string{
		managedLabel: trueValue,
		processLabel: strconv.Itoa(os.Getpid()),
		runLabel:     owner.run,
		hostLabel:    owner.host,
		runnerLabel:  owner.runner,
	}
	if owner.operator {
		labels[operatorLabel] = trueValue
	}

	return labels
}
