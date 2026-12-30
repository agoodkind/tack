package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/moby/moby/client"
)

// isolation stores the network that an isolated run uses. The zero value
// selects the shared network and enables the startup sweep of exited test
// processes.
var isolation struct {
	sync.Mutex

	network string
	project string
}

const (
	// Compose down cannot select SDK-created engines without a config-hash
	// label. The test cleanup removes them by project and service labels.
	composeProjectLabel = "com.docker.compose.project"
	composeServiceLabel = "com.docker.compose.service"
	composeOneOffLabel  = "com.docker.compose.oneoff"
	// isolatedServiceName is the service name that isolated engines record.
	// The Compose file declares no such service.
	isolatedServiceName = "testenv-engine"
)

// IsolateRun makes this process attach its engines to network and skip the
// startup sweep of other test processes' engines. The network must exist
// and must already include this process's runner container, as the network
// of the Compose project that runs the tests does. The engines also record
// project as their Compose project label, and project cleanup selects the
// engines by that label. [Release] removes this process's engines through
// their run label and never creates, labels, or removes the network.
// IsolateRun fails after a successful configuration or after this process
// starts an engine.
//
// The network and project must identify an existing test environment.
//
//	Network: tests_default
func IsolateRun(network, project string) error {
	if network == "" || project == "" {
		return errAnIsolatedRunNeedsTheNamesOfAnExistingDocker
	}

	if _, started := knownOwner(); started {
		return errIsolateRunMustRunBeforeThisProcessStartsAnEngine
	}

	isolation.Lock()
	defer isolation.Unlock()
	if isolation.network != "" {
		return errIsolateRunHasAlreadyConfiguredThisProcess
	}

	isolation.network = network
	isolation.project = project

	return nil
}

func isolationLabels(labels map[string]string) map[string]string {
	isolation.Lock()
	defer isolation.Unlock()
	if isolation.project != "" {
		labels[composeProjectLabel] = isolation.project
		labels[composeServiceLabel] = isolatedServiceName
		labels[composeOneOffLabel] = "False"
	}

	return labels
}

// activeNetwork returns the network that engines join.
func activeNetwork() string {
	isolation.Lock()
	defer isolation.Unlock()
	if isolation.network != "" {
		return isolation.network
	}

	return networkName
}

// isolated reports whether IsolateRun applies to this process.
func isolated() bool {
	isolation.Lock()
	defer isolation.Unlock()

	return isolation.network != ""
}

// requireIsolatedNetwork fails unless the isolated network exists.
func requireIsolatedNetwork(ctx context.Context, cli *client.Client) error {
	name := activeNetwork()
	if _, err := cli.NetworkInspect(
		ctx,
		name,
		client.NetworkInspectOptions{Scope: "", Verbose: false},
	); err != nil {
		slog.ErrorContext(ctx, "testenv.network.isolated_missing", slog.String("err", err.Error()))

		return fmt.Errorf("the isolated network %s does not exist: %w", name, err)
	}

	return nil
}

// decoyNeverProcess is the process ID that a decoy records. No process in
// the runner container has it.
const decoyNeverProcess = "999999"
