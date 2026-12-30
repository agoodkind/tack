// Package search provides the native OpenSearch control adapter.
package search

import (
	"context"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchtransport"
	"goodkind.io/tack/core/telemetry"
)

// Config contains the environment-backed settings for OpenSearch.
type Config struct {
	Endpoint       string
	CA             string
	Username       string
	Password       string
	RequestTimeout time.Duration
	MaxRetries     int
}

// Validate rejects incomplete or insecure native search settings.
//
// The endpoint must use HTTPS.
//
//	Config{Endpoint: "https://search:9200"}
func (c Config) Validate(ctx context.Context) error {
	parsed, err := url.Parse(c.Endpoint)
	if err != nil {
		wrapped := fmt.Errorf("parse search endpoint: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.config.endpoint_invalid",
			slog.String("err", wrapped.Error()),
		)

		return loggedModelError{err: wrapped}
	}

	if parsed.Scheme != "https" || parsed.Host == "" {
		return errInvalidSearchEndpoint
	}

	if strings.TrimSpace(c.Username) == "" || c.Password == "" {
		return errSearchCredentialsAreRequired
	}

	if c.RequestTimeout <= 0 || c.MaxRetries < 0 {
		return errSearchTimeoutAndRetriesMustBeValid
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(c.CA)) {
		return errSearchCAIsInvalid
	}

	return nil
}

// retryStatuses are the response statuses the official client retries.
// OpenSearch returns 429 when the ML Commons memory circuit breaker rejects
// a request because JVM heap use exceeds its threshold.
var retryStatuses = []int{
	http.StatusTooManyRequests,
	http.StatusBadGateway,
	http.StatusServiceUnavailable,
	http.StatusGatewayTimeout,
}

// retryBackoff waits one second per attempt before each client retry.
// OpenSearch refreshes the cached JVM statistics that the memory circuit
// breaker reads once per second.
func retryBackoff(attempt int) time.Duration {
	return time.Duration(attempt) * time.Second
}

// ClientConfig returns the official client settings for this configuration.
//
// The client sends every request to the one configured endpoint and never
// discovers other cluster members, because the environment's proxy selects
// the OpenSearch node.
//
//	opensearch.Config{}
func (c Config) ClientConfig(observer opensearchtransport.ConnectionObserver) opensearch.Config {
	discoverNodesOnStart := false
	pass := c.Password
	// Config.MaxRetries accepts 0 for one attempt per request. The official client
	// treats MaxRetries of 0 as its default of six retries and resends requests that time out.
	// A retry can repeat a point in time create or delete after the first attempt
	// already took effect. DisableRetry limits the client to one attempt.
	retriesDisabled := c.MaxRetries == 0

	return opensearch.Config{
		Addresses:             []string{c.Endpoint},
		Username:              c.Username,
		Password:              pass,
		CACert:                []byte(c.CA),
		RequestTimeout:        c.RequestTimeout,
		RetryOnStatus:         retryStatuses,
		MaxRetries:            c.MaxRetries,
		DisableRetry:          retriesDisabled,
		RetryBackoff:          retryBackoff,
		RetryBudget:           -1,
		EnableRetryOnTimeout:  true,
		Observer:              observer,
		DiscoverNodesOnStart:  &discoverNodesOnStart,
		DiscoverNodesInterval: -1,
	}
}

// predictClientConfig returns ClientConfig settings with RequestTimeout set
// to zero and EnableRetryOnTimeout set to false. The caller's deadline
// bounds the predict call. With MaxRetries set to zero, the client makes
// one attempt and does not retry any status. With a positive MaxRetries,
// the client retries responses with statuses in retryStatuses up to
// MaxRetries times and waits retryBackoff between attempts. A timeout does
// not trigger a retry.
func (c Config) predictClientConfig(
	observer opensearchtransport.ConnectionObserver,
) opensearch.Config {
	settings := c.ClientConfig(observer)
	settings.RequestTimeout = 0
	settings.EnableRetryOnTimeout = false

	return settings
}

// snapshotClientConfig limits the client to one attempt with the same
// RequestTimeout.
//
// Point in time creation does not accept an idempotency key. Retrying an
// applied create makes a second point in time that the audit record does not
// show.
//
// When a create fails without proof that the engine refused it, Open
// returns an error and the caller records the outcome as uncertain.
func (c Config) snapshotClientConfig(
	observer opensearchtransport.ConnectionObserver,
) opensearch.Config {
	settings := c.ClientConfig(observer)
	settings.DisableRetry = true

	return settings
}
