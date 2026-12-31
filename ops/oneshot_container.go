package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// runOneShot creates and runs a container, captures its output, and removes it.
// Deferred cleanup uses a non-cancellable context to remove the scratch
// container even after SIGINT interrupts a backup.
func runOneShot(
	ctx context.Context,
	cli *client.Client,
	log *slog.Logger,
	opts runOneShotOptions,
) (execResult, error) {
	err := ensureImage(ctx, cli, log, opts.Image)
	if err != nil {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.ensure_image_failed",
			slog.String("image", opts.Image),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("ensure one-shot image %q: %w", opts.Image, err)
	}

	cfg := &container.Config{
		Image:        opts.Image,
		Entrypoint:   opts.Entrypoint,
		Cmd:          opts.Cmd,
		Env:          opts.Env,
		User:         opts.User,
		AttachStdout: true,
		AttachStderr: true,
	}
	hostCfg := oneShotHostConfig(opts)
	created, err := cli.ContainerCreate(
		ctx,
		client.ContainerCreateOptions{
			Config:           cfg,
			HostConfig:       hostCfg,
			NetworkingConfig: netMode(opts.Network),
			Name:             opts.Name,
		},
	)
	if err != nil {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.create_failed",
			slog.String("image", opts.Image),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("create one-shot container: %w", err)
	}
	defer cleanupOneShot(ctx, cli, created.ID)
	if opts.PrivateOutput || len(opts.PrivateFiles) > 0 {
		return runPrivateOneShot(ctx, cli, created.ID, opts.PrivateFiles)
	}

	_, err = cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{})
	if err != nil {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.start_failed",
			slog.String("image", opts.Image),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("start one-shot container: %w", err)
	}

	waitRes := cli.ContainerWait(
		ctx,
		created.ID,
		client.ContainerWaitOptions{
			Condition: container.WaitConditionNotRunning,
		},
	)
	var exitCode int
	select {
	case res := <-waitRes.Result:
		exitCode = int(res.StatusCode)
	case waitErr := <-waitRes.Error:
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.wait_failed",
			slog.String("image", opts.Image),
			slog.String("err", waitErr.Error()),
		)

		return execResult{}, fmt.Errorf("wait one-shot container: %w", waitErr)
	case <-ctx.Done():
		return execResult{}, fmt.Errorf("wait one-shot container: %w", ctx.Err())
	}

	return oneShotLogs(ctx, cli, log, opts.Image, created.ID, exitCode)
}

func oneShotLogs(
	ctx context.Context,
	cli *client.Client,
	log *slog.Logger,
	image string,
	containerID string,
	exitCode int,
) (execResult, error) {
	logsRdr, err := cli.ContainerLogs(
		ctx,
		containerID,
		client.ContainerLogsOptions{
			ShowStdout: true,
			ShowStderr: true,
		},
	)
	if err != nil {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.logs_failed",
			slog.String("image", image),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("logs one-shot container: %w", err)
	}
	defer logsRdr.Close()
	var stdout, stderr bytes.Buffer
	_, err = stdcopy.StdCopy(&stdout, &stderr, logsRdr)
	if err != nil && !errors.Is(err, io.EOF) {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.stream_failed",
			slog.String("image", image),
			slog.String("err", err.Error()),
		)

		return execResult{}, fmt.Errorf("read one-shot logs: %w", err)
	}

	return execResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		ExitCode: exitCode,
	}, nil
}
