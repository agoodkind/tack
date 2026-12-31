//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"goodkind.io/tack/testenv"
)

type macRuntimeSummary struct {
	RuntimeExit      *int            `json:"runtime_exit"`
	ExitCode         int             `json:"exit_code"`
	RunnerID         string          `json:"runner_id"`
	Started          bool            `json:"started"`
	AttachComplete   bool            `json:"attach_complete"`
	EventsComplete   bool            `json:"events_complete"`
	AnonymousVolumes map[string]bool `json:"anonymous_volumes"`
	CreatedIDs       []string        `json:"created_ids"`
	Baseline         struct {
		Containers map[string]bool `json:"containers"`
		Networks   map[string]bool `json:"networks"`
		Volumes    map[string]bool `json:"volumes"`
	} `json:"baseline"`
	Operations []struct {
		Operation string `json:"operation"`
		ID        string `json:"id"`
	} `json:"operations"`
	Stages []struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	} `json:"stages"`
}

func macDockerFixture(t *testing.T) (testenv.MacTestOptions, *client.Client, string) {
	t.Helper()
	image := os.Getenv("TACK_TESTENV_RUNNER_IMAGE")
	if image == "" {
		t.Fatal("set TACK_TESTENV_RUNNER_IMAGE to the required existing immutable image ID")
	}
	options, _ := macFixture(t)
	options.Image = image
	digest := sha256.Sum256([]byte(options.Root))
	project := fmt.Sprintf("tack-runner-fixture-%x", digest[:8])
	t.Setenv("COMPOSE_PROJECT_NAME", project)
	options.TestArguments = []string{
		"-run=^TestMacRunner(Flags|Skip|CacheMarker)$",
		"-count=2",
		"-timeout=45s",
		"-tags=macrunnerfixture,runtimeaudit",
		"-skip=^TestMacRunnerSkip$",
	}
	contents, err := os.ReadFile("testdata/macrunnerfixture/runner_test.go")
	if err != nil {
		t.Fatal(err)
	}
	macWrite(t, options.Root, "integration/example_test.go", string(contents))
	macWrite(
		t,
		options.Root,
		"integration/go.mod",
		"module goodkind.io/tack/integration\n\ngo 1.27\n",
	)
	docker, err := client.New(
		client.WithHost("unix://" + filepath.Join(os.Getenv("HOME"), ".docker/run/docker.sock")),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docker.Close() })
	for _, suffix := range []string{"tack-test-go-cache", "tack-test-go-mod"} {
		name := project + "_" + suffix
		created, err := docker.VolumeCreate(
			t.Context(),
			client.VolumeCreateOptions{
				Name:   name,
				Labels: map[string]string{"tack.mac-runner-fixture": project},
			},
		)
		if err != nil || created.Volume.Name != name {
			t.Fatalf("create fixture cache %s: %v", name, err)
		}
		t.Cleanup(func() { macRemoveFixtureVolume(t, docker, name, project) })
	}
	if parent := os.Getenv("TACK_TESTENV_RUNNER_EVIDENCE_PARENT"); parent != "" {
		options.EvidenceDirectory = filepath.Join(parent, project)
	}
	return options, docker, project
}

func macRemoveFixtureVolume(t *testing.T, docker *client.Client, name, project string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	inspection, err := docker.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if err != nil || inspection.Volume.Labels["tack.mac-runner-fixture"] != project {
		t.Errorf("refuse fixture cache removal %s: %v", name, err)
		return
	}
	if _, err := docker.VolumeRemove(ctx, name, client.VolumeRemoveOptions{}); err != nil {
		t.Error(err)
	}
}
