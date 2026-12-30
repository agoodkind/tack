package testenv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"goodkind.io/tack/core/telemetry"
)

// removeDisposableOpenSearch logs the engine state, removes the engine and
// the address holder, then removes the data disk that the engine mounted.
func removeDisposableOpenSearch(
	t *testing.T,
	engineName string,
	created []string,
	disk openSearchDataDisk,
) {
	t.Helper()
	cleanup, stop := context.WithTimeout(context.WithoutCancel(t.Context()), provisionTimeout)
	defer stop()
	if engineName != "" {
		evidence, err := OpenSearchResourceEvidence(cleanup, engineName)
		t.Logf("disposable OpenSearch state before removal (read error %v):\n%s", err, evidence)
	}

	// The data disk removal runs even when the container removal fails, and
	// the test reports both errors.
	containerErr := removeContainers(cleanup, created)
	diskErr := removeDisposableDataDisk(cleanup, disk)
	if err := errors.Join(containerErr, diskErr); err != nil {
		t.Errorf(
			"remove disposable OpenSearch containers %v and data disk %s: %v",
			created,
			disk.helper,
			err,
		)

		return
	}

	t.Logf(
		"removed disposable OpenSearch containers %v, data disk helper %s, "+
			"volumes %s and %s, and loop device %s",
		created,
		disk.helper,
		disk.dataVolume,
		disk.imageVolume,
		disk.device,
	)
}

// removeDisposableDataDisk opens a Docker client and removes disk.
func removeDisposableDataDisk(ctx context.Context, disk openSearchDataDisk) error {
	cli, err := dockerClient(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = cli.Close() }()

	return removeOpenSearchDataDisk(ctx, cli, disk)
}

// MemoryCurrent returns the cgroup memory.current of the engine container.
//
// Read the value before and after a workload to compare memory use.
//
//	Memory bytes: 4194304
func (e *DisposableEngine) MemoryCurrent(t *testing.T) string {
	t.Helper()

	return strings.TrimSpace(e.run(t, "cat", "/sys/fs/cgroup/memory.current"))
}

// run runs command inside the engine and fails the test on a nonzero exit.
func (e *DisposableEngine) run(t *testing.T, command ...string) string {
	t.Helper()
	ctx := t.Context()
	cli, err := dockerClient(ctx)
	if err != nil {
		t.Fatalf("open docker client: %v", err)
	}

	defer func() { _ = cli.Close() }()
	output, code, err := execInContainer(ctx, cli, e.Fixture.Container, command)
	if err != nil || code != 0 {
		wrapped := fmt.Errorf(
			"run %v in %s: exit %d: %s: %w",
			command,
			e.Fixture.Container,
			code,
			output,
			err,
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.fixture_exec_failed",
			slog.String("err", wrapped.Error()),
		)
		t.Fatal(wrapped)
	}

	return output
}
