package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// engineName returns spec's fixed name when it sets one, and otherwise a
// name that belongs to this process alone.
func engineName(ctx context.Context, spec engineSpec) (string, error) {
	if spec.name != "" {
		return spec.name, nil
	}

	return generatedEngineName(ctx, spec.kind)
}

// generatedEngineName returns a container name for kind that belongs to
// this process alone, in the tack-testenv-<kind>-<pid>-<8 hex> form.
func generatedEngineName(ctx context.Context, kind string) (string, error) {
	suffix, err := randomHex(ctx, nameSuffixBytes)
	if err != nil {
		return "", err
	}

	return "tack-testenv-" + kind + "-" + strconv.Itoa(os.Getpid()) + "-" + suffix, nil
}

// ensureImage pulls spec's image unless the daemon already stores the
// requested platform variant.
func ensureImage(ctx context.Context, cli *client.Client, spec engineSpec) error {
	inspectOptions := []client.ImageInspectOption{}
	pullPlatforms := []ocispec.Platform{}
	if spec.platform != nil {
		inspectOptions = append(inspectOptions, client.ImageInspectWithPlatform(spec.platform))
		pullPlatforms = append(pullPlatforms, *spec.platform)
	}

	if _, err := cli.ImageInspect(ctx, spec.image, inspectOptions...); err == nil {
		return nil
	}

	pulled, err := cli.ImagePull(
		ctx,
		spec.image,
		client.ImagePullOptions{
			All:           false,
			RegistryAuth:  "",
			PrivilegeFunc: nil,
			Platforms:     pullPlatforms,
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.image.pull_failed", slog.String("err", err.Error()))

		return fmt.Errorf("pull image %s: %w", spec.image, err)
	}

	defer func() { _ = pulled.Close() }()
	if err := pulled.Wait(ctx); err != nil {
		slog.ErrorContext(ctx, "testenv.image.pull_failed", slog.String("err", err.Error()))

		return fmt.Errorf("pull image %s: %w", spec.image, err)
	}

	return nil
}

// pollInterval spaces readiness probes against a starting engine.
const pollInterval = 2 * time.Second

// sleepOrDone waits one poll interval and reports whether ctx is still
// live.
func sleepOrDone(ctx context.Context) bool {
	timer := time.NewTimer(pollInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
