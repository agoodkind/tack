package testenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

// maxCopiedFileSize bounds a file read out of a container; the only file
// read is a cluster file of one line.
const maxCopiedFileSize = 1 << 16

// execInContainer runs command inside a running container through the
// Docker SDK and returns its combined output and exit code.
func execInContainer(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	command []string,
) (string, int, error) {
	return execInContainerWithEnv(ctx, cli, containerName, command, nil)
}

// execInContainerWithEnv runs command like execInContainer with the
// KEY=VALUE entries of environment added to the command's environment.
func execInContainerWithEnv(
	ctx context.Context,
	cli *client.Client,
	containerName string,
	command []string,
	environment []string,
) (string, int, error) {
	created, err := cli.ExecCreate(
		ctx,
		containerName,
		client.ExecCreateOptions{
			Cmd:          command,
			Env:          environment,
			AttachStdout: true,
			AttachStderr: true,
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.exec.create_failed", slog.String("err", err.Error()))

		return "", 0, fmt.Errorf("exec in %s: %w", containerName, err)
	}

	attached, err := cli.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		slog.ErrorContext(ctx, "testenv.exec.attach_failed", slog.String("err", err.Error()))

		return "", 0, fmt.Errorf("attach exec in %s: %w", containerName, err)
	}
	defer attached.Close()
	stopClosing := context.AfterFunc(ctx, attached.Close)
	defer stopClosing()
	var output bytes.Buffer
	if _, err := stdcopy.StdCopy(&output, &output, attached.Reader); err != nil &&
		!errors.Is(err, io.EOF) {
		slog.ErrorContext(ctx, "testenv.exec.stream_failed", slog.String("err", err.Error()))

		return "", 0, fmt.Errorf("read exec output in %s: %w", containerName, err)
	}

	inspected, err := cli.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
	if err != nil {
		slog.ErrorContext(ctx, "testenv.exec.inspect_failed", slog.String("err", err.Error()))

		return "", 0, fmt.Errorf("inspect exec in %s: %w", containerName, err)
	}

	return output.String(), inspected.ExitCode, nil
}
