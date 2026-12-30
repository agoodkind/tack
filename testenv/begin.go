package testenv

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"goodkind.io/tack/core/telemetry"
)

func launchSearch(
	ctx context.Context,
	cli *client.Client,
	settings openSearchEngineSettings,
	holder engine,
	created []string,
	name string,
	certificates openSearchCertificates,
	securityFiles map[string][]byte,
	username string,
	pass string,
) (OpenSearchFixture, []string, error) {
	owner, err := prepareCreate(ctx, cli)
	if err != nil {
		return OpenSearchFixture{}, created, err
	}

	_, err = cli.ContainerCreate(
		ctx,
		client.ContainerCreateOptions{
			Config: &container.Config{
				Image: openSearchImage,
				Env: append(
					[]string{
						"discovery.type=single-node",
						"OPENSEARCH_JAVA_OPTS=" + openSearchJavaOptions,
						"DISABLE_INSTALL_DEMO_CONFIG=true",
					},
					settings.nodeSettings...,
				),
				Labels: ownerLabels(owner),
			},
			HostConfig:       openSearchHostConfig(holder.name, settings),
			NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: nil},
			Name:             name,
		},
	)
	if err != nil {
		wrapped := fmt.Errorf("create OpenSearch fixture %s: %w", name, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.fixture_create_failed",
			slog.String("err", wrapped.Error()),
			slog.String("container", name),
		)

		return OpenSearchFixture{}, created, wrapped
	}

	own(name)
	created = append(created, name)

	for path, contents := range map[string][]byte{
		"/usr/share/opensearch/config/opensearch.yml":     []byte(openSearchConfig),
		"/usr/share/opensearch/config/certs/ca.pem":       certificates.ca,
		"/usr/share/opensearch/config/certs/node.pem":     certificates.node,
		"/usr/share/opensearch/config/certs/node-key.pem": certificates.key,
	} {
		if err := writeContainerFileAs(
			ctx,
			cli,
			name,
			path,
			contents,
			openSearchOwner,
		); err != nil {
			return OpenSearchFixture{}, created, err
		}
	}

	if err := installOpenSearchSecurity(ctx, cli, name, securityFiles); err != nil {
		return OpenSearchFixture{}, created, err
	}

	if _, err := cli.ContainerStart(ctx, name, client.ContainerStartOptions{}); err != nil {
		wrapped := fmt.Errorf("start OpenSearch fixture %s: %w", name, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.fixture_start_failed",
			slog.String("err", wrapped.Error()),
			slog.String("container", name),
		)

		return OpenSearchFixture{}, created, wrapped
	}

	fixture := OpenSearchFixture{
		Endpoint:  "https://" + net.JoinHostPort(holder.address, openSearchPort),
		CA:        string(certificates.ca),
		Username:  username,
		Password:  pass,
		Container: name,
	}

	return verifySearch(ctx, cli, fixture, settings, created)
}

func verifySearch(
	ctx context.Context,
	cli *client.Client,
	fixture OpenSearchFixture,
	settings openSearchEngineSettings,
	created []string,
) (OpenSearchFixture, []string, error) {
	name := fixture.Container
	healthContext, stopWaiting := context.WithCancelCause(ctx)
	defer stopWaiting(nil)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.ErrorContext(
					ctx,
					"testenv.engine.wait_panicked",
					slog.String("err", fmt.Sprint(recovered)),
				)
			}
		}()
		cancelOnExit(healthContext, cli, name, stopWaiting)
	}()
	if err := waitForOpenSearchHealth(healthContext, fixture); err != nil {
		return OpenSearchFixture{}, created, engineStartFailure(
			ctx,
			cli,
			name,
			errors.Join(err, context.Cause(healthContext)),
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.fixture_started",
		slog.String("container", name),
		slog.Int64("memory_bytes", settings.memoryBytes),
		slog.String("data_volume", settings.dataVolume),
	)

	return fixture, created, nil
}
