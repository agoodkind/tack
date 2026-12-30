package testenv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"

	"github.com/moby/moby/client"
)

// Backends returns each server URL the proxy lists and its health status.
//
// Tests can check which members the proxy considers healthy.
//
//	https://search-2:9200 -> UP
func (c *OpenSearchCluster) Backends(t T) map[string]string {
	t.Helper()
	backends := map[string]string{}
	c.run(
		t,
		func(ctx context.Context, _ *client.Client) error {
			read, err := c.proxyBackends(ctx)
			backends = read

			return err
		},
	)

	return backends
}

// proxyBackends reads each configured server URL and its health status
// from the Traefik API. A server without a reported status maps to an
// empty string.
func (c *OpenSearchCluster) proxyBackends(ctx context.Context) (map[string]string, error) {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"http://"+c.proxy+traefikServiceAPI,
		nil,
	)
	if err != nil {
		slog.DebugContext(ctx, "testenv.proxy.request_failed", slog.String("reason", err.Error()))

		return nil, fixtureFailure(
			ctx,
			"proxyBackends",
			fmt.Errorf("%w: %s", errBuildProxyRequest, err.Error()),
		)
	}

	response, err := (&http.Client{Timeout: openSearchProbeTimeout}).Do(request)
	if err != nil {
		slog.DebugContext(ctx, "testenv.proxy.unavailable", slog.String("reason", err.Error()))

		return nil, fixtureFailure(
			ctx,
			"proxyBackends",
			fmt.Errorf("%w: %s", errReadProxy, err.Error()),
		)
	}

	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fixtureFailure(
			ctx,
			"proxyBackends",
			fmt.Errorf("%w %s", errProxyStatus, response.Status),
		)
	}

	var service traefikService
	if err := json.NewDecoder(response.Body).Decode(&service); err != nil {
		slog.DebugContext(ctx, "testenv.proxy.decode_failed", slog.String("reason", err.Error()))

		return nil, fixtureFailure(
			ctx,
			"proxyBackends",
			fmt.Errorf("%w: %s", errDecodeService, err.Error()),
		)
	}

	backends := make(map[string]string, len(service.LoadBalancer.Servers))
	for _, server := range service.LoadBalancer.Servers {
		backends[server.URL] = service.ServerStatus[server.URL]
	}

	return backends, nil
}

// waitForProxy polls the Traefik API until the proxy lists exactly the
// joined members. The proxy must report each running member UP and each
// stopped member DOWN.
func (c *OpenSearchCluster) waitForProxy(ctx context.Context) error {
	want := make(map[string]string, len(c.members))
	for _, member := range c.members {
		want[c.MemberEndpoint(member)] = backendUp
		if c.stopped[member] {
			want[c.MemberEndpoint(member)] = backendDown
		}
	}

	for {
		backends, err := c.proxyBackends(ctx)
		if err == nil && maps.Equal(backends, want) {
			return nil
		}

		last := fmt.Sprint(backends)
		if err != nil {
			last = err.Error()
		}

		if !sleepOrDone(ctx) {
			wrapped := fmt.Errorf(
				"wait for proxy %s backends %v, last %s: %w",
				c.proxy,
				want,
				last,
				ctx.Err(),
			)
			slog.ErrorContext(ctx, "testenv.proxy.wait_failed", slog.String("err", wrapped.Error()))

			return wrapped
		}
	}
}
