//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

func macRecoverInspectionFixture(t *testing.T, docker *client.Client, summary macOwnershipSummary) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for id, fixture := range summary.Fixtures.Containers {
			helper, err := docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
			if err != nil || helper.Container.Config == nil ||
				!maps.Equal(helper.Container.Config.Labels, fixture.Labels) ||
				fixture.Labels["io.goodkind.tack.testenv.runner"] != summary.RunnerID ||
				helper.Container.Name != "/"+fixture.Name {
				t.Errorf("refuse disk helper recovery %s: %v", id, err)
				continue
			}
			dataName, imageName := fixture.Name+"-data", fixture.Name+"-image"
			data, err := docker.VolumeInspect(ctx, dataName, client.VolumeInspectOptions{})
			if err != nil || !macFixtureSameOwner(data.Volume.Labels, fixture.Labels) ||
				data.Volume.Driver != "local" ||
				data.Volume.Options["type"] != "ext4" ||
				!strings.HasPrefix(data.Volume.Options["device"], "/dev/loop") {
				t.Errorf("refuse disk volume recovery %s: %v", dataName, err)
				continue
			}
			image, err := docker.VolumeInspect(ctx, imageName, client.VolumeInspectOptions{})
			if err != nil || !macFixtureSameOwner(image.Volume.Labels, fixture.Labels) {
				t.Errorf("refuse image volume recovery %s: %v", imageName, err)
				continue
			}
			mounted := false
			for _, point := range helper.Container.Mounts {
				if point.Name == imageName && point.Destination == "/disk" {
					mounted = true
				}
			}
			output, err := macFixtureExec(
				ctx,
				docker,
				id,
				[]string{"losetup", "-j", "/disk/data.img"},
			)
			if !mounted || err != nil ||
				!strings.HasPrefix(output, data.Volume.Options["device"]+":") {
				t.Errorf(
					"refuse disk recovery without matching mount and loop device: %s: %v",
					output,
					err,
				)
				continue
			}
			if _, err := docker.VolumeRemove(
				ctx,
				dataName,
				client.VolumeRemoveOptions{},
			); err != nil {
				t.Error(err)
				continue
			}
			if _, err := macFixtureExec(
				ctx,
				docker,
				id,
				[]string{"losetup", "-d", data.Volume.Options["device"]},
			); err != nil {
				t.Error(err)
				continue
			}
			if _, err := docker.ContainerRemove(
				ctx,
				id,
				client.ContainerRemoveOptions{Force: true},
			); err != nil {
				t.Error(err)
				continue
			}
			if _, err := docker.VolumeRemove(
				ctx,
				imageName,
				client.VolumeRemoveOptions{},
			); err != nil {
				t.Error(err)
			}
		}
	})
}

func macFixtureSameOwner(left, right map[string]string) bool {
	for _, key := range []string{
		"io.goodkind.tack.testenv",
		"io.goodkind.tack.testenv.runner",
		"io.goodkind.tack.testenv.host",
		"io.goodkind.tack.testenv.process",
		"io.goodkind.tack.testenv.run",
	} {
		if left[key] == "" || left[key] != right[key] {
			return false
		}
	}
	return true
}

func macFixtureExec(
	ctx context.Context,
	docker *client.Client,
	id string,
	command []string,
) (string, error) {
	created, err := docker.ExecCreate(
		ctx,
		id,
		client.ExecCreateOptions{Cmd: command, AttachStdout: true, AttachStderr: true},
	)
	if err != nil {
		return "", err
	}
	attached, err := docker.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		return "", err
	}
	defer attached.Close()
	var output bytes.Buffer
	if _, err := stdcopy.StdCopy(&output, &output, attached.Reader); err != nil && err != io.EOF {
		return "", err
	}
	inspection, err := docker.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
	if err != nil {
		return "", err
	}
	if inspection.ExitCode != 0 {
		return "", fmt.Errorf("fixture exec exited %d: %s", inspection.ExitCode, output.String())
	}
	return output.String(), nil
}
