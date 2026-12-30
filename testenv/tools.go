package testenv

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/moby/moby/client"
)

func startFDBBackupAgent(ctx context.Context, cli *client.Client, name string) error {
	created, err := cli.ExecCreate(
		ctx,
		name,
		client.ExecCreateOptions{
			Cmd: []string{
				"backup_agent",
				"-C",
				containerClusterFile,
				"--logdir",
				"/var/fdb/logs",
			},
			AttachStdout: false,
			AttachStderr: false,
		},
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.snapshot.agent_create_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("create snapshot agent in %s: %w", name, err)
	}

	_, err = cli.ExecStart(ctx, created.ID, client.ExecStartOptions{Detach: true, TTY: false})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"testenv.snapshot.agent_start_failed",
			slog.String("err", err.Error()),
		)

		return fmt.Errorf("start snapshot agent in %s: %w", name, err)
	}

	return nil
}

func runFDBBackupCommand(
	ctx context.Context,
	cli *client.Client,
	name string,
	command []string,
) (string, error) {
	output, exitCode, err := execInContainer(ctx, cli, name, command)
	if err != nil {
		return "", err
	}

	if exitCode != 0 {
		failure := fmt.Errorf(
			"%s in %s %w %d: %s",
			command[0],
			name,
			errCommandExit,
			exitCode,
			output,
		)
		slog.ErrorContext(
			ctx,
			"testenv.snapshot.command_failed",
			slog.String("err", failure.Error()),
			slog.String("container", name),
		)

		return "", failure
	}

	return output, nil
}

func failFDBBackup(t T, err error) {
	_, _ = fmt.Fprintln(t.Output(), "FoundationDB snapshot failed:", err)
	t.FailNow()
}
