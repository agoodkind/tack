//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"goodkind.io/tack/testenv"
)

func TestMacRunnerDockerRemovedContainer(t *testing.T) {
	options, docker, project := macDockerFixture(t)
	options.TestArguments = []string{
		"-run=^TestMacRunnerSignal$",
		"-count=1",
		"-timeout=3m",
		"-tags=macrunnerfixture,runtimeaudit",
	}
	type completion struct {
		result testenv.MacTestResult
		err    error
	}
	completed := make(chan completion, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	received := false
	t.Cleanup(func() {
		if received {
			return
		}
		cancel()
		select {
		case <-completed:
		case <-time.After(2 * time.Minute):
			t.Error("fixture runner did not finish after cancellation")
		}
	})
	go func() {
		result, err := testenv.RunMacTests(ctx, options)
		completed <- completion{result, err}
	}()
	id := macWaitFixtureReady(t, options.EvidenceDirectory)
	inspection, err := docker.ContainerInspect(t.Context(), id, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	configuration := inspection.Container.Config
	if configuration == nil || configuration.Labels["com.docker.compose.project"] != project ||
		configuration.Labels["io.goodkind.tack.mac-runner.native"] != "true" ||
		configuration.Labels["io.goodkind.tack.mac-runner.root"] != options.Root {
		t.Fatal("refuse to remove a container without exact fixture ownership")
	}
	var volume string
	for _, point := range inspection.Container.Mounts {
		if point.Destination == "/tmp/tack-test" && point.Type == mount.TypeVolume {
			volume = point.Name
		}
	}
	if volume == "" || volume == project+"_tack-test-go-cache" ||
		volume == project+"_tack-test-go-mod" {
		t.Fatal("fixture did not observe a distinct temporary volume")
	}
	t.Cleanup(func() {
		if _, err := docker.VolumeRemove(
			context.Background(),
			volume,
			client.VolumeRemoveOptions{},
		); err != nil &&
			!errdefs.IsNotFound(err) {
			t.Error(err)
		}
	})
	if _, err := docker.ContainerRemove(
		t.Context(),
		id,
		client.ContainerRemoveOptions{Force: true},
	); err != nil {
		t.Fatal(err)
	}
	intervention := fmt.Sprintf(
		"{\"operation\":\"fixture container remove without volumes\",\"container\":%q,\"temporary_volume\":%q}\n",
		id,
		volume,
	)
	if err := os.WriteFile(
		filepath.Join(options.EvidenceDirectory, "fixture-intervention.json"),
		[]byte(intervention),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	completionResult := <-completed
	received = true
	if completionResult.err == nil || completionResult.result.ExitCode != 1 {
		t.Fatalf(
			"external removal did not preserve the primary failure: result=%+v error=%v",
			completionResult.result,
			completionResult.err,
		)
	}
	macRuntimeEvidence(t, options, docker)
	summary := macCorrectionEvidence(t, options.EvidenceDirectory)
	macRequireFinalLogFailure(t, options.EvidenceDirectory, id)
	recorded := summary.TemporaryVolumes[id]
	if recorded.Name != volume || !recorded.Absent || recorded.IdentityError != "" ||
		len(summary.UnknownResources) != 0 {
		t.Fatalf("missing container did not require known temporary-volume absence: %+v", summary)
	}
}

func macWaitFixtureReady(t *testing.T, directory string) string {
	t.Helper()
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			contents, err := os.ReadFile(filepath.Join(directory, "runtime.log"))
			if err != nil || !strings.Contains(string(contents), "MAC_RUNNER_SIGNAL_READY") {
				macRequireRunnerActive(t, directory)
				continue
			}
			identity, err := os.ReadFile(filepath.Join(directory, "outer-id.txt"))
			if err != nil {
				t.Fatal(err)
			}
			return strings.TrimSpace(string(identity))
		case <-timer.C:
			t.Fatal("fixture did not report actual runtime readiness")
		}
	}
}
