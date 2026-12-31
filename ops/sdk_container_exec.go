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
// exit code. Use containerExecStreaming for large output to avoid buffering
// it.
//
// Cancellation closes the attached connection to end the read. The Engine
// API does not support killing an exec; the command continues until it exits
// or its container stops. Restore drill probes run in scratch containers
// that cleanupRestoreDrill force-removes, killing their processes. Commands
// in live containers (provisioning's fdbcli and seed, and export's tar)
// finish on their own.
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

// containerExecStreaming writes stdout directly to the supplied writer and
// returns stderr and the exit code. Backup dumps can exceed container memory;
// buffering a ysql_dump used 3.78 GB VmRSS before an out-of-memory kill on
// 2026-05-10.
func containerExecStreaming(
	ctx context.Context,
	cli *client.Client,
	containerID string,
	cmd []string,
	envVars []string,
	stdout io.Writer,
) (int, string, error) {
	created, err := cli.ExecCreate(
		ctx,
		containerID,
		client.ExecCreateOptions{
			Cmd:          cmd,
			Env:          envVars,
			AttachStdout: true,
			AttachStderr: true,
		},
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec_stream.create_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return 0, "", fmt.Errorf("exec create: %w", err)
	}

	att, err := cli.ExecAttach(ctx, created.ID, client.ExecAttachOptions{})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec_stream.attach_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return 0, "", fmt.Errorf("exec attach: %w", err)
	}
	defer att.Close()
	// Cancellation closes the stream, not the command, as in containerExec.
	stopClosing := context.AfterFunc(ctx, att.Close)
	defer stopClosing()
	var stderrBuf bytes.Buffer
	_, err = stdcopy.StdCopy(stdout, &stderrBuf, att.Reader)
	if err != nil && !errors.Is(err, io.EOF) {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec_stream.copy_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return 0, stderrBuf.String(), fmt.Errorf("exec stream copy: %w", err)
	}

	insp, err := cli.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"ops.docker.exec_stream.inspect_failed",
			slog.String("container", containerID),
			slog.String("err", err.Error()),
		)

		return 0, stderrBuf.String(), fmt.Errorf("exec inspect: %w", err)
	}

	return insp.ExitCode, stderrBuf.String(), nil
}
