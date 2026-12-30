package testenv

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/client"
)

// FoundationDBBackup is a completed snapshot of the test process's
// cluster.
type FoundationDBBackup struct {
	containerName string
	url           string
	directory     string
}

// BackupFoundationDB runs fdbbackup from the pinned engine image and
// returns after the snapshot completes.
//
// A restore test can reuse the backup after changing the source data.
//
//	Source value before backup: blue
func BackupFoundationDB(testCase T) FoundationDBBackup {
	testCase.Helper()
	ctx, cancel := context.WithTimeout(testCase.Context(), provisionTimeout)
	defer cancel()
	name := filepath.Base(filepath.Dir(FoundationDB(testCase)))
	cli, err := dockerClient(ctx)
	if err != nil {
		failFDBBackup(testCase, err)
	}

	defer func() { _ = cli.Close() }()
	suffix, err := randomHex(ctx, nameSuffixBytes)
	if err != nil {
		failFDBBackup(testCase, err)
	}

	directory := "/var/fdb/search-acceptance-backup-" + suffix
	if err := startFDBBackupAgent(ctx, cli, name); err != nil {
		failFDBBackup(testCase, err)
	}

	command := []string{
		backupCommand,
		"start",
		"-C",
		containerClusterFile,
		"-d",
		"file://" + directory,
		"-w",
	}
	output, err := runFDBBackupCommand(ctx, cli, name, command)
	if err != nil {
		failFDBBackup(testCase, err)
	}

	_, _ = fmt.Fprintln(
		testCase.Output(),
		"FoundationDB snapshot completed:",
		strings.TrimSpace(output),
	)
	status, err := runFDBBackupCommand(
		ctx,
		cli,
		name,
		[]string{backupCommand, "status", "-C", containerClusterFile},
	)
	if err != nil {
		failFDBBackup(testCase, err)
	}

	if !strings.Contains(strings.ToLower(status), "completed") {
		failFDBBackup(testCase, fmt.Errorf("%w: %s", errSnapshotHasNoCompletedStatus, status))
	}

	_, _ = fmt.Fprintln(
		testCase.Output(),
		"FoundationDB snapshot status:",
		strings.TrimSpace(status),
	)
	output, err = runFDBBackupCommand(
		ctx,
		cli,
		name,
		[]string{"find", directory, "-maxdepth", "1", "-type", "d", "-name", "backup-*"},
	)
	if err != nil {
		failFDBBackup(testCase, err)
	}

	paths := strings.Fields(output)
	if len(paths) != 1 {
		failFDBBackup(
			testCase,
			fmt.Errorf(
				"%w %d backup directories, want one: %s",
				errSnapshotContains,
				len(paths),
				output,
			),
		)
	}

	return FoundationDBBackup{containerName: name, url: "file://" + paths[0], directory: directory}
}

// Restore restores the snapshot into a fresh test cluster and returns its
// file. The test removes the restored cluster when it ends.
//
// The returned cluster file identifies the restore destination.
//
//	Value after restoring the backup: blue
func (backup FoundationDBBackup) Restore(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), provisionTimeout)
	defer cancel()
	cluster, err := provisionFoundationDB(ctx)
	if err != nil {
		failFDBBackup(t, err)
	}

	removeFoundationDBAfterTest(t, cluster)
	target := filepath.Base(filepath.Dir(cluster))
	cli, err := dockerClient(ctx)
	if err != nil {
		failFDBBackup(t, err)
	}

	defer func() { _ = cli.Close() }()
	copied, err := cli.CopyFromContainer(
		ctx,
		backup.containerName,
		client.CopyFromContainerOptions{SourcePath: backup.directory},
	)
	if err != nil {
		failFDBBackup(t, fmt.Errorf("copy completed snapshot: %w", err))
	}

	defer func() { _ = copied.Content.Close() }()
	if _, err := cli.CopyToContainer(
		ctx,
		target,
		client.CopyToContainerOptions{
			DestinationPath:           "/var/fdb",
			Content:                   copied.Content,
			AllowOverwriteDirWithFile: false,
			CopyUIDGID:                true,
		},
	); err != nil {
		failFDBBackup(t, fmt.Errorf("copy snapshot into fresh cluster: %w", err))
	}

	if err := startFDBBackupAgent(ctx, cli, target); err != nil {
		failFDBBackup(t, err)
	}

	output, err := runFDBBackupCommand(
		ctx,
		cli,
		target,
		[]string{
			"fdbrestore",
			"start",
			"--dest-cluster-file",
			containerClusterFile,
			"-r",
			backup.url,
			"--waitfordone",
		},
	)
	if err != nil {
		failFDBBackup(t, err)
	}

	_, _ = fmt.Fprintln(
		t.Output(),
		"FoundationDB snapshot restored into",
		target,
		":",
		strings.TrimSpace(output),
	)

	return cluster
}
