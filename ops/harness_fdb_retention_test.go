//go:build integration

package ops_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/testenv"
)

type retentionFDBWindow struct {
	MinVersion int64 `json:"min_version"`
	MaxVersion int64 `json:"max_version"`
}

func retentionFDBTestConfig(t *testing.T, cfg *config.Config) string {
	t.Helper()
	return retentionFDBTestConfigWithKnobs(t, cfg, nil)
}

func retentionFDBTestConfigWithKnobs(
	t *testing.T,
	cfg *config.Config,
	knobs map[string]string,
) string {
	t.Helper()
	cluster := testenv.FreshFoundationDBWithKnobs(t, knobs)
	cfg.BackupFDBImage = "foundationdb/foundationdb:7.4.6"
	cfg.BackupFDBNetwork = "tack-testenv"
	cfg.BackupFDBContinuous = true
	cfg.OpsFDBClusterDir = retentionFDBTestClusterDir(t, cluster)
	testenv.ConfigureFoundationDB(t, cluster, "writemode on; set retention-key retained-value")
	retentionFDBTestAgent(t, cluster)
	return cluster
}

func retentionFDBTestClusterDir(t *testing.T, cluster string) string {
	t.Helper()
	directory := testenv.SharedDir(t)
	contents, err := os.ReadFile(cluster)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "fdb.cluster"), contents, 0o644); err != nil {
		t.Fatal(err)
	}
	return directory
}

func retentionFDBTestAgent(t *testing.T, cluster string) {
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
			Cmd: []string{
				"backup_agent",
				"-C",
				"/var/fdb/fdb.cluster",
				"--logdir",
				"/var/fdb/logs",
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ExecStart(
		t.Context(),
		created.ID,
		client.ExecStartOptions{Detach: true},
	); err != nil {
		t.Fatal(err)
	}
}

func retentionFDBTestURL(cfg *config.Config, name string) string {
	query := url.Values{
		"bucket":            {cfg.BackupS3BucketMain},
		"region":            {cfg.BackupS3Region},
		"secure_connection": {"0"},
	}
	destination := url.URL{
		Scheme:   "blobstore",
		Host:     strings.TrimPrefix(cfg.BackupS3Endpoint, "http://"),
		Path:     "/" + name,
		User:     url.UserPassword(cfg.BackupS3AccessKey, cfg.BackupS3SecretKey),
		RawQuery: query.Encode(),
	}
	return destination.String()
}

func retentionFDBTestStart(t *testing.T, cfg *config.Config, cluster string) string {
	t.Helper()
	return retentionFDBTestStartEvery(t, cfg, cluster, "5")
}

func retentionFDBTestStartEvery(
	t *testing.T,
	cfg *config.Config,
	cluster string,
	snapshotSeconds string,
) string {
	t.Helper()
	name := time.Now().UTC().Format("20060102T150405Z")
	retentionFDBTestExec(
		t,
		cfg,
		cluster,
		[]string{
			"fdbbackup",
			"start",
			"-C",
			"/var/fdb/fdb.cluster",
			"-d",
			retentionFDBTestURL(cfg, name),
			"-z",
			"--snapshot-interval",
			snapshotSeconds,
		},
	)
	return name
}
