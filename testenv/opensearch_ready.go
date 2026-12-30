package testenv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"
	"goodkind.io/tack/core/telemetry"
)

// openSearchProbeTimeout bounds one readiness request.
const openSearchProbeTimeout = 10 * time.Second

// waitForOpenSearchHealth polls cluster health with the fixture's credentials
// until the engine returns HTTP 200.
// The security plugin rejects requests until its index exists. An HTTP 200
// requires completed TLS, authentication, and security initialization.
func waitForOpenSearchHealth(ctx context.Context, fixture OpenSearchFixture) error {
	client, err := newOpenSearchProbeClient(fixture)
	if err != nil {
		wrapped := fmt.Errorf("create OpenSearch readiness client: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.fixture_health_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	defer func() { _ = client.Close() }()
	var lastFailure string

	for {
		response, err := opensearch.Execute[json.RawMessage](
			ctx,
			client,
			http.MethodGet,
			&opensearchapi.ClusterHealthReq{
				Indices: nil,
				Header:  nil,
				Params:  &opensearchapi.ClusterHealthParams{},
			},
			nil,
		)
		switch {
		case err != nil:
			lastFailure = err.Error()
		case response.StatusCode == http.StatusOK:
			return nil
		default:
			lastFailure = fmt.Sprintf("status %d", response.StatusCode)
		}

		if !sleepOrDone(ctx) {
			wrapped := fmt.Errorf(
				"wait for authenticated OpenSearch health at %s: %s: %w",
				fixture.Endpoint,
				lastFailure,
				ctx.Err(),
			)
			telemetry.L(ctx).ErrorContext(
				ctx,
				"search.fixture_health_failed",
				slog.String("err", wrapped.Error()),
			)

			return wrapped
		}
	}
}

func newOpenSearchProbeClient(fixture OpenSearchFixture) (*opensearch.Client, error) {
	discover := false

	probe, err := opensearch.NewClient(opensearch.Config{
		Addresses:             []string{fixture.Endpoint},
		CACert:                []byte(fixture.CA),
		Username:              fixture.Username,
		Password:              fixture.Password,
		RequestTimeout:        openSearchProbeTimeout,
		DisableRetry:          true,
		RetryBudget:           -1,
		DiscoverNodesOnStart:  &discover,
		DiscoverNodesInterval: -1,
	})
	if err != nil {
		slog.Error("testenv.opensearch.probe_client_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("create OpenSearch probe client: %w", err)
	}

	return probe, nil
}
