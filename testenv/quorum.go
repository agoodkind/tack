package testenv

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/client"
)

const (
	// foundationDBProcessPort is the port every test FoundationDB process
	// listens on.
	foundationDBProcessPort = "4500"
	// foundationDBDataDirectory is the data directory of each process.
	foundationDBDataDirectory = "/var/fdb/data"
	// foundationDBDataMount sizes the memory file system mounted at each
	// data directory. FoundationDB refuses an exclusion that leaves less than
	// 10 percent of the storage space free, and it measures that space on the
	// data directory. On the runner's shared disk, that measurement follows
	// the free space that other tests leave.
	foundationDBDataMount = "size=2g"
	// foundationDBJoiningClass is the process class of every process after
	// the coordinator.
	foundationDBJoiningClass = "storage"
)

// FoundationDBProcesses is a FoundationDB cluster of several processes
// that one test started.
type FoundationDBProcesses struct {
	// ClusterFile is the path of a local copy of the cluster file.
	ClusterFile string
	// Addresses are the processes' IP:port addresses on the engines' network.
	// The first process is the only coordinator.
	Addresses []string
}

// FoundationDBCluster starts a FoundationDB cluster with the given number
// of processes, configures it with single redundancy, and waits until
// every process belongs to the cluster and the cluster reports healthy
// data. The test removes every container of the cluster when it ends.
//
// The process count includes the coordinator.
//
//	3 processes -> 1 coordinator and 2 additional processes
func FoundationDBCluster(t *testing.T, processes int) FoundationDBProcesses {
	t.Helper()
	skipWhenShort(t)
	if processes < 1 {
		t.Fatalf("FoundationDBCluster needs at least one process, got %d", processes)
	}

	ctx, cancel := context.WithTimeout(t.Context(), provisionTimeout)
	defer cancel()
	image, err := serviceImage(ctx, foundationDBService)
	if err != nil {
		t.Fatalf("read the FoundationDB image: %v", err)
	}

	cli, err := dockerClient(ctx)
	if err != nil {
		t.Fatalf("create a Docker client for the FoundationDB cluster: %v", err)
	}

	defer func() { _ = cli.Close() }()
	cluster, names, err := startFoundationDBProcesses(ctx, cli, image, processes)
	removeFoundationDBClusterAfterTest(t, names, cluster.ClusterFile)
	if err != nil {
		t.Fatalf("start the FoundationDB cluster: %v", err)
	}

	slog.InfoContext(
		ctx,
		"testenv.foundationdb_cluster.ready",
		slog.String("container", names[0]),
		slog.Int("processes", processes),
	)

	return cluster
}

// startFoundationDBProcesses starts the coordinator, then each other
// process with the coordinator's cluster file, and configures the
// database. It returns the names of every container it started, also on
// failure.
func startFoundationDBProcesses(
	ctx context.Context,
	cli *client.Client,
	image string,
	processes int,
) (FoundationDBProcesses, []string, error) {
	cluster := FoundationDBProcesses{ClusterFile: "", Addresses: nil}
	environment := []string{"FDB_NETWORKING_MODE=container", "FDB_PORT=" + foundationDBProcessPort}
	dataMount := map[string]string{foundationDBDataDirectory: foundationDBDataMount}
	coordinator, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:     foundationDBKind,
			image:    image,
			platform: nil,
			cmd:      nil,
			env:      environment,
			tmpfs:    dataMount,

			files:         nil,
			entrypoint:    nil,
			networkOf:     "",
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
		},
	)
	if err != nil {
		return cluster, nil, err
	}

	names := []string{coordinator.name}
	cluster.Addresses = append(
		cluster.Addresses,
		net.JoinHostPort(coordinator.address, foundationDBProcessPort),
	)
	contents, err := waitForClusterFile(ctx, cli, coordinator.name)
	if err != nil {
		return cluster, names, err
	}

	// Each joining process takes the storage class. The coordinator keeps
	// every other role, so excluding a joining process moves only data.
	joining := slices.Concat(
		environment,
		[]string{
			"FDB_CLUSTER_FILE_CONTENTS=" + strings.TrimSpace(string(contents)),
			"FDB_PROCESS_CLASS=" + foundationDBJoiningClass,
		},
	)

	for range processes - 1 {
		started, err := startEngine(
			ctx,
			cli,
			engineSpec{
				kind:     foundationDBKind,
				image:    image,
				platform: nil,
				cmd:      nil,
				env:      joining,
				tmpfs:    dataMount,

				files:         nil,
				entrypoint:    nil,
				networkOf:     "",
				name:          "",
				healthcheck:   nil,
				attachNetwork: "",
				ipv4Address:   netip.Addr{},
				extraHosts:    nil,
				privileged:    false,
			},
		)
		if err != nil {
			return cluster, names, err
		}

		names = append(names, started.name)
		cluster.Addresses = append(
			cluster.Addresses,
			net.JoinHostPort(started.address, foundationDBProcessPort),
		)
	}

	if err := ensureConfigured(ctx, cli, coordinator.name); err != nil {
		return cluster, names, err
	}

	if err := waitForHealthyCluster(ctx, cli, coordinator.name, processes); err != nil {
		return cluster, names, err
	}

	cluster.ClusterFile, err = writeClusterFile(ctx, coordinator.name, contents)

	return cluster, names, err
}
