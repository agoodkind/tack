//go:build integration

package testenv_test

import (
	"errors"
	"os"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
	"golang.org/x/sys/unix"

	"goodkind.io/tack/core/clock"
)

// stopEngineChild sends stop to the child if it still runs and waits for it to
// exit.
func stopEngineChild(t *testing.T, child engineChild, stop unix.Signal) {
	t.Helper()
	if child.command.ProcessState != nil {
		return
	}
	if err := child.command.Process.Signal(stop); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("send %v to engine child %d: %v", stop, child.command.Process.Pid, err)
	}
	_ = child.command.Wait()
}

// killEngineChildGroup sends SIGKILL to the child and its run watcher and
// waits for the child to exit.
func killEngineChildGroup(t *testing.T, child engineChild) {
	t.Helper()
	if err := unix.Kill(-child.command.Process.Pid, unix.SIGKILL); err != nil {
		t.Fatalf(
			"send SIGKILL to the process group of engine child %d: %v",
			child.command.Process.Pid,
			err,
		)
	}
	_ = child.command.Wait()
}

// waitForEngineRemoved waits until Docker removes the child's engine
// container.
func waitForEngineRemoved(t *testing.T, child engineChild) {
	t.Helper()
	deadline := clock.Now().Add(engineRemovalLimit)
	for clock.Now().Before(deadline) {
		if !engineExists(t, child) {
			return
		}
		time.Sleep(enginePollInterval)
	}
	t.Fatalf(
		"engine %s of child %d still exists after %s",
		child.container,
		child.command.Process.Pid,
		engineRemovalLimit,
	)
}

// requireEngine fails the test unless the child's engine container exists
// exactly when present is true.
func requireEngine(t *testing.T, child engineChild, present bool) {
	t.Helper()
	exists := engineExists(t, child)
	if exists && !present {
		t.Fatalf("engine %s of child %d still exists", child.container, child.command.Process.Pid)
	}
	if !exists && present {
		t.Fatalf("engine %s of child %d is gone", child.container, child.command.Process.Pid)
	}
}

// engineExists reports whether the child's engine container exists.
func engineExists(t *testing.T, child engineChild) bool {
	t.Helper()
	cli, err := client.New(client.WithHost(client.DefaultDockerHost))
	if err != nil {
		t.Fatalf("build a Docker client: %v", err)
	}
	defer func() { _ = cli.Close() }()
	_, err = cli.ContainerInspect(
		t.Context(),
		child.container,
		client.ContainerInspectOptions{Size: false},
	)
	if cerrdefs.IsNotFound(err) {
		return false
	}
	if err != nil {
		t.Fatalf("inspect engine %s: %v", child.container, err)
	}
	return true
}
