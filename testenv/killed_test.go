//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"goodkind.io/tack/testenv"
)

// TestMacRunnerDockerFixtureKilledProcess runs testenv.RunMacTests with a
// fixture test binary. The binary creates its engines, cluster, proxy,
// network, and anonymous volume. It then sends SIGKILL to itself without
// running cleanup. A verified native Mac runner does not start the run
// watcher. The test requires exit status 1. It requires the outer runner to
// remove every recorded resource and report complete cleanup.
func TestMacRunnerDockerFixtureKilledProcess(t *testing.T) {
	macRequireEndedBinaryCleanup(t, "Killed")
}

// TestMacRunnerDockerFixtureTerminatedProcess runs a fixture test binary that
// creates its resources and then sends SIGTERM to itself. It requires the
// runtime log to show that releaseOnSignal received the signal.
func TestMacRunnerDockerFixtureTerminatedProcess(t *testing.T) {
	evidence := macRequireEndedBinaryCleanup(t, "Terminated")
	contents, err := os.ReadFile(filepath.Join(evidence, "runtime.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents), "testenv.signal.received") {
		t.Errorf("the runtime log in %s lacks testenv.signal.received", evidence)
	}
}

// macRequireEndedBinaryCleanup runs testenv.RunMacTests with a fixture mode
// that ends the test binary early. It requires exit status 1, the absence of
// every recorded resource, and complete cleanup. It returns the evidence
// directory.
func macRequireEndedBinaryCleanup(t *testing.T, mode string) string {
	t.Helper()
	options, docker, _ := macOwnershipFixture(t, mode)
	result, err := testenv.RunMacTests(t.Context(), options)
	if err != nil || result.ExitCode != 1 {
		t.Errorf("%s test binary: result=%+v error=%v", mode, result, err)
	}
	summary := macOwnershipEvidence(t, options.EvidenceDirectory)
	macRequireOwnedAbsent(t, docker, summary)
	if !summary.Attribution || !summary.Cleanup || !summary.FullCleanup {
		t.Errorf("%s test binary did not finish cleanup: %+v", mode, summary)
	}
	return options.EvidenceDirectory
}

func TestMacRunnerDockerFixtureOtherProcess(t *testing.T) {
	options, docker, project := macOwnershipFixture(t, "Release")
	independent := macIndependentOwner(t, docker, options, project)
	result, err := testenv.RunMacTests(t.Context(), options)
	if err != nil || result.ExitCode != 0 {
		t.Errorf("fixture release: result=%+v error=%v", result, err)
	}
	summary := macOwnershipEvidence(t, options.EvidenceDirectory)
	macRequireOwnedAbsent(t, docker, summary)
	if !summary.FullCleanup {
		t.Errorf("fixture release did not finish cleanup: %+v", summary)
	}
	inspection, err := docker.ContainerInspect(
		t.Context(),
		independent,
		client.ContainerInspectOptions{},
	)
	if err != nil || inspection.Container.State == nil || !inspection.Container.State.Running {
		t.Errorf(
			"independent active engine did not survive native release: %s: %v",
			independent,
			err,
		)
	}
	if _, found := summary.Fixtures.Containers[independent]; found {
		t.Error("native invocation attributed another process's engine")
	}
	if errdefs.IsNotFound(err) {
		t.FailNow()
	}
}
