// deploy_verify.go checks that app and audit-consumer containers run the
// images specified by deployment. It reports a mismatch if Compose retains
// or restores a stale image. The build workflow creates images, and the configs
// deployment installs them. This command only reads the Docker daemon.

package ops

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/moby/moby/client"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
)

// runDeployVerify compares container images with supplied index digests or
// registry digests recorded by the daemon for expected tags. It returns printed
// results and an external audit target for each checked container.
func runDeployVerify(
	ctx context.Context,
	cfg *config.Config,
	explicitTag string,
	services []string,
	digests deployIndexDigests,
) (audit.OperatorReadOutput, error) {
	targets := deployVerifyTargets(cfg, explicitTag, services)
	cli, err := newDockerClient(ctx)
	if err != nil {
		return audit.OperatorReadOutput{}, deployVerifyFailure(ctx, err)
	}

	defer func() { _ = cli.Close() }()

	replicas, err := serviceReplicas(ctx, cli, cfg.DeployComposeProject, targets)
	if err != nil {
		return audit.OperatorReadOutput{}, deployVerifyFailure(ctx, err)
	}

	var lines []string
	if digests != nil {
		lines, err = verifyIndexDigests(ctx, cli, replicas, digests)
	} else {
		lines, err = verifyLocalTagDigests(ctx, cli, replicas)
	}

	if err != nil {
		return audit.OperatorReadOutput{}, deployVerifyFailure(ctx, err)
	}

	slog.InfoContext(ctx, "ops.deploy.verify.completed", slog.Int("containers", len(replicas)))

	return audit.OperatorReadOutput{
		Payload: []byte(strings.Join(lines, "\n")),
	}, nil
}

// deployVerifyFailure logs err and adds the command name.
func deployVerifyFailure(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "ops.deploy.verify.failed", slog.String("err", err.Error()))

	return fmt.Errorf("ops deploy verify: %w", err)
}

// verifyLocalTagDigests compares each replica's digest with its expected
// image's registry digest from the daemon.
func verifyLocalTagDigests(
	ctx context.Context,
	cli *client.Client,
	replicas []serviceReplica,
) ([]string, error) {
	lines := make([]string, 0, len(replicas))
	for _, replica := range replicas {
		slog.DebugContext(
			ctx,
			"ops.deploy.verify.target",
			slog.String("container", replica.Container),
			slog.String("image_ref", replica.Image),
		)
		expected, err := inspectImageDigest(ctx, cli, replica.Image)
		if err != nil {
			return nil, err
		}

		if expected == "" {
			err := &opsError{
				message: "this daemon does not record a registry digest for image " + replica.Image,
			}
			slog.ErrorContext(ctx, "ops.deploy.verify.no_expected", slog.String("err", err.Error()))

			return nil, err
		}

		actual, err := containerImageDigest(ctx, cli, replica.Container)
		if err != nil {
			return nil, err
		}

		if err := compareDigests(replica.Container, expected, actual); err != nil {
			slog.ErrorContext(
				ctx,
				"ops.deploy.verify.mismatch",
				slog.String("container", replica.Container),
				slog.String("expected", expected),
				slog.String("actual", actual),
				slog.String("err", err.Error()),
			)

			return nil, err
		}

		lines = append(lines, replica.Container+" runs "+replica.Image+" ("+expected+", local tag)")
	}

	return lines, nil
}
