//go:build integration

package testenv_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func diagnosticHelper(
	t *testing.T,
	cli *client.Client,
	image string,
	labels map[string]string,
	entrypoint []string,
	command []string,
) string {
	t.Helper()
	created, err := cli.ContainerCreate(
		t.Context(),
		client.ContainerCreateOptions{
			Config: &container.Config{
				Image:      image,
				Entrypoint: entrypoint,
				Cmd:        command,
				Labels:     labels,
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := cli.ContainerRemove(
			context.Background(),
			created.ID,
			client.ContainerRemoveOptions{Force: true, RemoveVolumes: true},
		)
		if err != nil && !cerrdefs.IsNotFound(err) {
			t.Error(err)
		}
	})
	if _, err := cli.ContainerStart(
		t.Context(),
		created.ID,
		client.ContainerStartOptions{},
	); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func waitForDiagnosticExit(t *testing.T, cli *client.Client, identifier string) {
	t.Helper()
	waiting := cli.ContainerWait(
		t.Context(),
		identifier,
		client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning},
	)
	select {
	case <-waiting.Result:
	case err := <-waiting.Error:
		t.Fatal(err)
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
}

func readCleanupDiagnostics(t *testing.T, output []byte) map[string]string {
	t.Helper()
	diagnostics := make(map[string]string)
	lines := bufio.NewScanner(bytes.NewReader(output))
	lines.Buffer(make([]byte, 1024), 128<<10)
	for lines.Scan() {
		var record struct {
			Message     string `json:"msg"`
			Container   string `json:"container"`
			Diagnostics string `json:"err"`
		}
		if err := json.Unmarshal(lines.Bytes(), &record); err != nil {
			t.Fatal(err)
		}
		if record.Message == "testenv.engine.exited" {
			diagnostics[record.Container] = record.Diagnostics
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return diagnostics
}
