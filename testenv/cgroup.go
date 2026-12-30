package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/moby/moby/client"
	"goodkind.io/tack/core/clock"
)

// ContainerCPUSample contains the cumulative cgroup v2 CPU counters of one
// container at one instant.
type ContainerCPUSample struct {
	Container        string
	UsageMicros      int64
	ThrottledMicros  int64
	ThrottledPeriods int64
}

// FoundationDBContainer returns the container that serves a cluster file
// created by FoundationDB or FreshFoundationDB.
//
// The parent directory supplies the container name.
//
//	/tmp/db1/fdb.cluster -> db1
func FoundationDBContainer(clusterFile string) string {
	return filepath.Base(filepath.Dir(clusterFile))
}

// RunnerContainer returns the ID of the container this test process runs
// in, or an empty string when the process runs on the host.
//
// Host processes can use the empty result to skip container inspection.
//
//	Host process -> ""
func RunnerContainer(ctx context.Context) (string, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	runner, err := selfContainer(ctx, cli)
	if err != nil {
		return "", err
	}

	slog.InfoContext(ctx, "testenv.runner.identified", slog.String("container", runner))

	return runner, nil
}

// ContainerResourceLimits reports HostConfig NanoCPUs and Memory, cgroup
// cpu.max and memory.max, and the Docker daemon CPU count and total memory
// for an engine this process started or the container this process runs
// in.
//
// The report includes both Docker settings and effective limits.
//
//	Output: cpu.max="max 100000"
func ContainerResourceLimits(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, resourceTimeoutSeconds*time.Second)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	if err := requireEvidenceContainer(ctx, cli, name); err != nil {
		return "", err
	}

	inspected, err := cli.ContainerInspect(ctx, name, client.ContainerInspectOptions{Size: false})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.resources.inspect_failed",
			slog.String("container", name),
			slog.String("err", err.Error()),
		)

		return "", fmt.Errorf("inspect resource container %s: %w", name, err)
	}

	info, err := cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		slog.ErrorContext(ctx, "testenv.resources.info_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("read Docker daemon information: %w", err)
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(
		&output,
		"container=%s at=%s nano_cpus=%d memory=%d daemon_cpus=%d daemon_memory=%d",
		name,
		clock.Now().UTC().Format(time.RFC3339Nano),
		inspected.Container.HostConfig.NanoCPUs,
		inspected.Container.HostConfig.Memory,
		info.Info.NCPU,
		info.Info.MemTotal,
	)

	for _, file := range []string{"cpu.max", "memory.max"} {
		contents, err := readCgroupFile(ctx, cli, name, file)
		if err != nil {
			return output.String(), err
		}

		_, _ = fmt.Fprintf(&output, " %s=%q", file, contents)
	}

	slog.InfoContext(ctx, "testenv.resources.limits_read", slog.String("container", name))

	return output.String(), nil
}

// ContainerCPU reads the cgroup cpu.stat counters of an engine this
// process started or of the container this process runs in.
//
// Subtract two samples to measure CPU use during a test.
//
//	UsageMicros: 250000
func ContainerCPU(ctx context.Context, name string) (ContainerCPUSample, error) {
	empty := ContainerCPUSample{
		Container:        name,
		UsageMicros:      0,
		ThrottledMicros:  0,
		ThrottledPeriods: 0,
	}
	ctx, cancel := context.WithTimeout(ctx, resourceTimeoutSeconds*time.Second)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err != nil {
		return empty, err
	}

	defer func() { _ = cli.Close() }()
	if err := requireEvidenceContainer(ctx, cli, name); err != nil {
		return empty, err
	}

	contents, err := readCgroupFile(ctx, cli, name, "cpu.stat")
	if err != nil {
		return empty, err
	}

	sample, err := parseCPUStat(name, contents)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.resources.cpu_stat_invalid",
			slog.String("container", name),
			slog.String("err", err.Error()),
		)

		return empty, err
	}

	slog.DebugContext(ctx, "testenv.resources.cpu_sampled", slog.String("container", name))

	return sample, nil
}
