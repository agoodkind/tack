//go:build integration

package testenv_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"goodkind.io/tack/testenv"
)

const (
	// engineChildVariable enables TestEngineChild when its environment value
	// is not empty.
	engineChildVariable = "TACK_TESTENV_ENGINE_CHILD"
	// engineChildReady is the prefix of the line that TestEngineChild prints after
	// its engine starts. The rest of the line is the engine container name.
	engineChildReady = "testenv engine child ready: "
	// engineChildLifetime bounds how long TestEngineChild waits for the parent
	// test to stop it.
	engineChildLifetime = 10 * time.Minute
	// engineRemovalLimit bounds the wait for a run watcher to remove an engine.
	engineRemovalLimit = time.Minute
	// enginePollInterval separates the checks for a removed engine.
	enginePollInterval = time.Second
)

// engineChild records a child test process and the name of the engine container
// it started.
type engineChild struct {
	command   *exec.Cmd
	container string
}

// TestEngineChild skips unless engineChildVariable has a nonempty environment
// value. It starts a FoundationDB engine, prints engineChildReady followed by the
// engine container name, and waits for a signal from the parent test.
func TestEngineChild(t *testing.T) {
	if os.Getenv(engineChildVariable) == "" {
		t.Skip("runs only as a child process of TestReleaseKeepsEnginesOfRunningProcesses")
	}
	clusterFile := testenv.FoundationDB(t)
	_, _ = fmt.Println(engineChildReady + testenv.FoundationDBContainer(clusterFile))
	time.Sleep(engineChildLifetime)
	t.Error("the parent test did not stop this process")
}

// TestReleaseKeepsEnginesOfRunningProcesses starts two children with
// separate FoundationDB engines and checks that SIGTERM removes only the
// first engine. It checks that the run watcher removes the second engine
// after SIGKILL ends the second child. It checks that SIGKILL to the
// process group of a third child leaves the third engine until a fourth
// child starts its first engine. It then checks that SIGINT removes the
// fourth engine.
func TestReleaseKeepsEnginesOfRunningProcesses(t *testing.T) {
	testenv.RequireDocker(t)
	first := startEngineChild(t)
	second := startEngineChild(t)
	stopEngineChild(t, first, unix.SIGTERM)
	requireEngine(t, first, false)
	requireEngine(t, second, true)
	stopEngineChild(t, second, unix.SIGKILL)
	waitForEngineRemoved(t, second)
	third := startEngineChild(t)
	killEngineChildGroup(t, third)
	requireEngine(t, third, true)
	fourth := startEngineChild(t)
	requireEngine(t, third, false)
	requireEngine(t, fourth, true)
	stopEngineChild(t, fourth, unix.SIGINT)
	requireEngine(t, fourth, false)
}

// startEngineChild starts this test binary as a child that runs TestEngineChild
// and returns after the child reports its engine container name. It registers
// cleanup that sends SIGTERM if the child still runs.
func startEngineChild(t *testing.T) engineChild {
	t.Helper()
	command := exec.CommandContext(
		context.WithoutCancel(t.Context()),
		os.Args[0],
		"-test.run=^TestEngineChild$",
		"-test.v",
	)
	command.Env = append(os.Environ(), engineChildVariable+"=1")
	command.Stderr = os.Stderr
	command.SysProcAttr = &unix.SysProcAttr{Setpgid: true}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatalf("connect to the engine child output: %v", err)
	}
	if err := command.Start(); err != nil {
		t.Fatalf("start an engine child: %v", err)
	}
	child := engineChild{command: command, container: ""}
	t.Cleanup(func() { stopEngineChild(t, child, unix.SIGTERM) })
	reported := make(chan string, 1)
	go func() {
		lines := bufio.NewScanner(output)
		container := ""
		for lines.Scan() {
			name, found := strings.CutPrefix(lines.Text(), engineChildReady)
			if found && container == "" {
				container = name
				reported <- container
			}
		}
		if container == "" {
			reported <- ""
		}
	}()
	child.container = <-reported
	if child.container == "" {
		t.Fatalf("engine child %d exited before it started an engine", command.Process.Pid)
	}
	return child
}
