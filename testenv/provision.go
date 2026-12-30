package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"

	"goodkind.io/tack/core/telemetry"
)

const (
	// openSearchAdminUser is the internal user the fixture creates and
	// returns.
	openSearchAdminUser = "admin"
	// openSearchHolderSeconds is how long the address holder sleeps, which is
	// longer than any test binary runs.
	openSearchHolderSeconds = "2147483647"
	// openSearchPort is the engine's HTTPS port.
	openSearchPort = "9200"
	// The ML Commons memory breaker rejects predictions when used heap is at
	// or above 85 percent.
	openSearchJavaOptions = "-Xms3g -Xmx3g -XX:G1PeriodicGCInterval=5000"
)

// provisionOpenSearch starts one engine and returns the fixture after
// authenticated health succeeds, with the names of every container it
// created, also on failure. The engine shares the network stack of an
// address holder container that only sleeps. The node certificate and the
// fixture endpoint both use the holder's address. A process on the Docker
// host and a process on the tack-testenv network both connect to that
// address. The address stays assigned while the engine is stopped.
func provisionOpenSearch(
	ctx context.Context,
	settings openSearchEngineSettings,
) (OpenSearchFixture, []string, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return OpenSearchFixture{}, nil, err
	}

	defer func() { _ = cli.Close() }()
	holder, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:       "opensearch-address",
			image:      openSearchImage,
			platform:   nil,
			entrypoint: []string{sleepCommand},
			cmd:        []string{openSearchHolderSeconds},
			env:        nil,

			files:         nil,
			networkOf:     "",
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
			tmpfs:         nil,
		},
	)
	if err != nil {
		return OpenSearchFixture{}, nil, err
	}

	created := []string{holder.name}
	suffix, err := randomHex(ctx, nameSuffixBytes)
	if err != nil {
		wrapped := fmt.Errorf("generate OpenSearch container suffix: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.fixture_name_failed",
			slog.String("err", wrapped.Error()),
		)

		return OpenSearchFixture{}, created, wrapped
	}

	name := "tack-testenv-opensearch-" + strconv.Itoa(os.Getpid()) + "-" + suffix
	certificates, err := openSearchCertificatesForSettings(
		ctx,
		net.ParseIP(holder.address),
		settings.administratorDirectory,
	)
	if err != nil {
		return OpenSearchFixture{}, created, err
	}

	securityFiles, username, pass, err := prepareOpenSearchSecurity(ctx, settings)
	if err != nil {
		return OpenSearchFixture{}, created, err
	}

	return launchSearch(
		ctx,
		cli,
		settings,
		holder,
		created,
		name,
		certificates,
		securityFiles,
		username,
		pass,
	)
}
