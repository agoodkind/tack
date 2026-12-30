package testenv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/client"
)

// foundationDBStatus is the part of `status json` that lists the processes
// and reports the health of the stored data.
type foundationDBStatus struct {
	Cluster struct {
		Processes map[string]struct{} `json:"processes"`
		Data      struct {
			State struct {
				Healthy bool   `json:"healthy"`
				Name    string `json:"name"`
			} `json:"state"`
		} `json:"data"`
	} `json:"cluster"`
}

// waitForHealthyCluster polls `status json` until the cluster reports want
// processes and healthy data, so data distribution is running before a
// test moves data.
func waitForHealthyCluster(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	want int,
) error {
	reported, state := 0, ""

	for {
		output, exitCode, err := fdbcli(ctx, cli, containerName, "status json")
		if err != nil {
			return err
		}

		var status foundationDBStatus
		healthy := false
		if exitCode == 0 {
			if err := json.Unmarshal([]byte(output), &status); err != nil {
				slog.ErrorContext(
					ctx,
					"testenv.foundationdb_cluster.status_unreadable",
					slog.String("err", err.Error()),
				)

				return fmt.Errorf("parse the status json of %s: %w", containerName, err)
			}

			reported, state = len(status.Cluster.Processes), status.Cluster.Data.State.Name
			healthy = status.Cluster.Data.State.Healthy
		}

		if reported == want && healthy {
			return nil
		}

		if !sleepOrDone(ctx) {
			return fmt.Errorf(
				"%w %d of %d processes and data state %q before the deadline",
				errTheFoundationDBClusterReported,
				reported,
				want,
				state,
			)
		}
	}
}

// removeFoundationDBClusterAfterTest removes the cluster's containers and
// the directory of its cluster file when the test ends.
func removeFoundationDBClusterAfterTest(t *testing.T, names []string, clusterFile string) {
	t.Helper()
	slog.InfoContext(
		t.Context(),
		"testenv.foundationdb_cluster.removal_registered",
		slog.String("containers", strings.Join(names, ",")),
	)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), provisionTimeout)
		defer cancel()
		if err := removeContainers(cleanup, names); err != nil {
			t.Errorf("remove FoundationDB cluster containers %v: %v", names, err)
		}

		if clusterFile == "" {
			return
		}

		if err := os.RemoveAll(filepath.Dir(clusterFile)); err != nil {
			t.Errorf("remove FoundationDB cluster file %s: %v", clusterFile, err)
		}
	})
}
