package ops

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

// containerExec runs cmd in an existing container and returns its output and
// exit code.
//
// Cancellation closes Docker’s output stream. Docker keeps running cmd
// until it exits or its container stops. Restore drill cleanup removes
// temporary containers and stops any probes still running in them.
func containerExec(
	ctx context.Context,
	cli *client.Client,
	containerID string,
	cmd []string,
) (execResult, error) {
	created, err := cli.ExecCreate(
		ctx,
		containerID,
		client.ExecCreateOptions{
			Cmd:          cmd,
			AttachStdout: true,
			AttachStderr: true,
		},
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec.create_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("exec create: %w", err)
	}

	att, err := cli.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec.attach_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("exec attach: %w", err)
	}
	defer att.Close()
	stopClosing := context.AfterFunc(ctx, att.Close)
	defer stopClosing()
	var stdout, stderr bytes.Buffer
	_, err = stdcopy.StdCopy(&stdout, &stderr, att.Reader)
	if err != nil && !errors.Is(err, io.EOF) {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec.stream_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("exec stream: %w", err)
	}

	insp, err := cli.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec.inspect_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("exec inspect: %w", err)
	}

	return execResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		ExitCode: insp.ExitCode,
	}, nil
}
