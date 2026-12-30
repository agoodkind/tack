//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"

	"goodkind.io/tack/testenv"
)

func TestMacRunnerDockerFixtureMutation(t *testing.T) {
	options, docker, project := macOwnershipFixture(t, "Mutation")
	marker, err := docker.ContainerCreate(
		t.Context(),
		client.ContainerCreateOptions{
			Name: project + "-mutation-baseline",
			Config: &container.Config{
				Image:  options.Image,
				Labels: map[string]string{"tack.mac-runner-fixture": project},
			},
			HostConfig: &container.HostConfig{
				Mounts: []mount.Mount{
					{
						Type:   mount.TypeVolume,
						Source: project + "_tack-test-go-cache",
						Target: "/root/.cache/go-build",
					},
					{
						Type:   mount.TypeVolume,
						Source: project + "_tack-test-go-mod",
						Target: "/go/pkg/mod",
					},
				},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := docker.ContainerRemove(
			context.Background(),
			marker.ID,
			client.ContainerRemoveOptions{},
		); err != nil {
			t.Error(err)
		}
	})
	result, err := testenv.RunMacTests(t.Context(), options)
	if err == nil || result.ExitCode != 1 || !strings.Contains(err.Error(), "source hash changed") {
		t.Errorf("source mutation: result=%+v error=%v", result, err)
	}
	summary := macOwnershipEvidence(t, options.EvidenceDirectory)
	macRequireOwnedAbsent(t, docker, summary)
	if !summary.FullCleanup {
		t.Errorf("source mutation prevented fixture cleanup: %+v", summary)
	}
	if _, err := docker.ContainerInspect(
		t.Context(),
		marker.ID,
		client.ContainerInspectOptions{},
	); err != nil {
		t.Errorf("source mutation removed baseline marker: %v", err)
	}
	macCacheMarker(t, docker, marker.ID, "/root/.cache/go-build/mac-runner-marker")
	macCacheMarker(t, docker, marker.ID, "/go/pkg/mod/mac-runner-marker")
}

func TestMacRunnerDockerFixtureAdmissionRefusals(t *testing.T) {
	for mode, reason := range map[string]string{
		"MissingAdmission":    "open required native runner admission",
		"MismatchedAdmission": "does not match inspected runner identity",
	} {
		t.Run(
			mode,
			func(t *testing.T) {
				options, docker, _ := macOwnershipFixture(t, mode)
				result, err := testenv.RunMacTests(t.Context(), options)
				if err != nil || result.ExitCode != 1 {
					t.Errorf("admission refusal: result=%+v error=%v", result, err)
				}
				contents, err := os.ReadFile(
					filepath.Join(options.EvidenceDirectory, "runtime.log"),
				)
				if err != nil || !strings.Contains(string(contents), reason) {
					t.Errorf(
						"admission did not refuse for the required reason: %s: %v",
						contents,
						err,
					)
				}
				summary := macOwnershipEvidence(t, options.EvidenceDirectory)
				if len(summary.Fixtures.Containers) != 0 {
					t.Error("refused native runner created inner fixtures")
				}
				macRuntimeEvidence(t, options, docker)
			},
		)
	}
}
