//go:build integration

package ops_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/ops"
	"goodkind.io/tack/testenv"
)

// retentionFDBTestWindow waits until backup name is restorable past version
// after, and returns its restorable versions from describe without
// --version-timestamps.
func retentionFDBTestWindow(
	t *testing.T,
	cfg *config.Config,
	cluster string,
	name string,
	after int64,
) retentionFDBWindow {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		output := retentionFDBTestExec(
			t,
			cfg,
			cluster,
			[]string{
				"fdbbackup",
				"describe",
				"-d",
				retentionFDBTestURL(cfg, name),
				"-C",
				"/var/fdb/fdb.cluster",
			},
		)
		minVersion, maxVersion, restorable, err := ops.RestorableVersionsFromDescribe(output)
		if err != nil {
			t.Fatalf("read the restorable window of backup %s: %v", name, err)
		}
		if restorable && maxVersion > after {
			return retentionFDBWindow{MinVersion: minVersion, MaxVersion: maxVersion}
		}
		select {
		case <-ctx.Done():
			t.Fatalf(
				"backup %s did not establish a restorable window after version %d",
				name,
				after,
			)
		case <-ticker.C:
		}
	}
}

func retentionFDBTestExec(
	t *testing.T,
	cfg *config.Config,
	cluster string,
	command []string,
) string {
	t.Helper()
	output, exitCode := retentionFDBTestExecResult(t, cfg, cluster, command)
	if exitCode != 0 {
		t.Fatal(fmt.Errorf("native %s exited %d: %s", command[0], exitCode, output))
	}
	return output
}

// retentionFDBTestExecResult runs command in the cluster container and returns
// its output, with the object store credentials redacted, and its exit code.
func retentionFDBTestExecResult(
	t *testing.T,
	cfg *config.Config,
	cluster string,
	command []string,
) (string, int) {
	t.Helper()
	cli, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	created, err := cli.ExecCreate(
		t.Context(),
		testenv.FoundationDBContainer(cluster),
		client.ExecCreateOptions{
			Cmd:          command,
			AttachStdout: true,
			AttachStderr: true,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	attached, err := cli.ExecAttach(t.Context(), created.ID, client.ExecAttachOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer attached.Close()
	var stdout, stderr bytes.Buffer
	if _, err := stdcopy.StdCopy(&stdout, &stderr, attached.Reader); err != nil {
		t.Fatal(err)
	}
	state, err := cli.ExecInspect(t.Context(), created.ID, client.ExecInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	output := stdout.String() + stderr.String()
	for _, credential := range []string{cfg.BackupS3AccessKey, cfg.BackupS3SecretKey} {
		output = strings.ReplaceAll(output, credential, "[redacted]")
	}
	return output, state.ExitCode
}
