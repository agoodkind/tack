package testenv

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/moby/moby/client"
)

// objectStoreStopSeconds is how long a stop waits for the engine to exit
// before killing it. The engine does not exit on SIGTERM within seconds,
// and an outage needs no clean shutdown, so a stop kills it at once.
const objectStoreStopSeconds = 0

// StopObjectStore kills the engine in containerName to simulate an outage.
//
// The engine's buckets stay on its volume for [StartObjectStore].
//
//	Effect: The object store refuses new connections.
func StopObjectStore(t T, containerName string) {
	t.Helper()
	skipWhenShort(t)
	if err := stopObjectStore(t.Context(), containerName); err != nil {
		_, _ = fmt.Fprintf(t.Output(), "testenv: %v\n", err)
		t.FailNow()
	}
}

// StartObjectStore starts the stopped engine in containerName and returns
// its endpoint once it stores objects again.
//
// The restarted engine serves objects that the test wrote before the outage.
//
//	Object key after restart: reports/day-1
func StartObjectStore(testCase T, containerName string) string {
	testCase.Helper()
	skipWhenShort(testCase)
	endpoint, err := startObjectStore(testCase.Context(), containerName)
	if err != nil {
		_, _ = fmt.Fprintf(testCase.Output(), "testenv: %v\n", err)
		testCase.FailNow()
	}

	return endpoint
}

// stopObjectStore stops the engine's container.
func stopObjectStore(ctx context.Context, containerName string) error {
	cli, err := dockerClient(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = cli.Close() }()
	timeout := objectStoreStopSeconds
	if _, err := cli.ContainerStop(
		ctx,
		containerName,
		client.ContainerStopOptions{Signal: "", Timeout: &timeout},
	); err != nil {
		slog.ErrorContext(ctx, "testenv.objectstore.stop_failed", slog.String("err", err.Error()))

		return fmt.Errorf("stop container %s: %w", containerName, err)
	}

	slog.InfoContext(ctx, "testenv.objectstore.stopped", slog.String("container", containerName))

	return nil
}

// startObjectStore starts the engine's container and waits, bounded by
// provisionTimeout, until it stores an object.
func startObjectStore(ctx context.Context, containerName string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, provisionTimeout)
	defer cancel()
	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	if _, err := cli.ContainerStart(
		ctx,
		containerName,
		client.ContainerStartOptions{},
	); err != nil {
		slog.ErrorContext(ctx, "testenv.objectstore.start_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("start container %s: %w", containerName, err)
	}

	access, err := waitForObjectStore(ctx, cli, containerName)
	if err != nil {
		return "", err
	}

	slog.InfoContext(
		ctx,
		"testenv.objectstore.started",
		slog.String("container", containerName),
		slog.String("endpoint", access.Endpoint),
	)

	return access.Endpoint, nil
}
