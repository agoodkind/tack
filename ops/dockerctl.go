// Docker SDK helpers manage the container runtime.
// client.FromEnv reads DOCKER_HOST, DOCKER_CERT_PATH, and DOCKER_TLS_VERIFY.
// Commands use the guest daemon through the socket tack-ops mounts.

package ops

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/moby/moby/client"
)

// newDockerClient uses Docker environment settings and logs connection
// failures.
func newDockerClient(ctx context.Context) (*client.Client, error) {
	slog.DebugContext(ctx, "ops.docker.client.connect", slog.String("scope", "env"))
	cli, err := client.New(client.FromEnv)
	if err != nil {
		slog.ErrorContext(ctx, "ops.docker.client.connect_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("docker client: %w", err)
	}

	return cli, nil
}

// execResult records one exec's stdout, stderr, and exit code.
type execResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// ensureImage pulls the image when inspection fails. ContainerCreate does not
// pull missing images, including on fresh hosts or after image cleanup.
// ImagePull uses anonymous access for the public alpine and foundationdb
// images.
func ensureImage(ctx context.Context, cli *client.Client, log *slog.Logger, image string) error {
	_, err := cli.ImageInspect(ctx, image)
	if err == nil {
		return nil
	}

	body, pullErr := cli.ImagePull(ctx, image, client.ImagePullOptions{})
	if pullErr != nil {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.pull_failed",
			slog.String("image", image),
			slog.String("err", pullErr.Error()),
		)

		return fmt.Errorf("pull one-shot image %q: %w", image, pullErr)
	}

	drainErr := drainProgressStream(ctx, log, body, "ops.docker.run_once.pull")
	_ = body.Close()
	if drainErr != nil {
		log.ErrorContext(
			ctx,
			"ops.docker.run_once.pull_stream_failed",
			slog.String("image", image),
			slog.String("err", drainErr.Error()),
		)

		return fmt.Errorf("drain pull stream for one-shot image %q: %w", image, drainErr)
	}

	log.InfoContext(ctx, "ops.docker.run_once.image_pulled", slog.String("image", image))

	return nil
}

// runOneShotOptions configures a single-use container, like docker run --rm.
type runOneShotOptions struct {
	Image      string
	Network    string   // Empty selects the default network.
	Entrypoint []string // This optional value overrides the image entrypoint.
	Cmd        []string
	Env        []string // Entries use KEY=VAL form.
	Binds      []string // Entries use host:container[:ro] form.
	ExtraHosts []string // Entries use hostname:ip form for /etc/hosts.
	Name       string   // This optional value sets the container name.
	// User overrides the image user with uid:gid when set.
	User          string            //exhaustruct:optional
	PrivateFiles  map[string][]byte //exhaustruct:optional
	PrivateOutput bool              //exhaustruct:optional
}
