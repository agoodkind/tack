package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/cli"
)

const expectedOpenSearchVersion = "3.10.1"

var errSearchVersionMismatch = errors.New("search server version does not match expected release")

func runSearchVerify(ctx context.Context, factory *cli.Factory) error {
	logger := telemetry.L(ctx)
	topology, err := config.LoadSearchTopology(ctx)
	if err != nil {
		wrapped := fmt.Errorf("load search topology: %w", err)
		logger.ErrorContext(
			ctx,
			"search.verify.topology_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	adapter, err := newSearchMaintenanceAdapter(ctx, factory.Cfg)
	if err != nil {
		wrapped := fmt.Errorf("create search adapter: %w", err)
		logger.ErrorContext(
			ctx,
			"search.verify.adapter_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	closeAdapter := searchAdapterCloser(ctx, adapter)
	defer func() { _ = closeAdapter() }()

	if err := verifySearchServer(ctx, adapter); err != nil {
		return err
	}

	index, err := readServingSearchIndex(ctx, factory)
	if err != nil {
		return err
	}

	if err := verifySearchPhysical(ctx, adapter, topology, index); err != nil {
		return err
	}

	if err := verifySearchEndpoints(ctx, adapter, factory.Cfg.SearchEndpoint); err != nil {
		return err
	}

	if err := closeAdapter(); err != nil {
		return fmt.Errorf("close search adapter: %w", err)
	}

	return nil
}

// searchAdapterCloser lets successful commands report a close failure.
// Deferred cleanup still closes the adapter on earlier failures.
func searchAdapterCloser(ctx context.Context, adapter *search.Adapter) func() error {
	return sync.OnceValue(func() error { return adapter.Close(ctx) })
}

// verifySearchEndpoints requires the official client to have used only the
// configured stable endpoint.
func verifySearchEndpoints(ctx context.Context, adapter *search.Adapter, configured string) error {
	logger := telemetry.L(ctx)
	endpoints, err := adapter.Endpoints(ctx)
	if err != nil {
		wrapped := fmt.Errorf("read search client endpoints: %w", err)
		logger.ErrorContext(
			ctx,
			"search.verify.endpoints_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	want := strings.TrimRight(configured, "/")
	if len(endpoints) != 1 || endpoints[0] != want {
		wrapped := &opsError{
			message: fmt.Sprintf("search client used endpoints %q, want only %q", endpoints, want),
		}
		logger.ErrorContext(
			ctx,
			"search.verify.endpoints_mismatch",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}

func verifySearchServer(ctx context.Context, adapter *search.Adapter) error {
	logger := telemetry.L(ctx)
	if err := adapter.Ping(ctx); err != nil {
		wrapped := fmt.Errorf("verify search endpoint: %w", err)
		logger.ErrorContext(ctx, "search.verify.ping_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}

	version, err := adapter.ServerVersion(ctx)
	if err != nil {
		wrapped := fmt.Errorf("read search server version: %w", err)
		logger.ErrorContext(
			ctx,
			"search.verify.version_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	if version != expectedOpenSearchVersion {
		wrapped := fmt.Errorf(
			"%w: got %q, want %q",
			errSearchVersionMismatch,
			version,
			expectedOpenSearchVersion,
		)
		logger.ErrorContext(
			ctx,
			"search.verify.version_mismatch",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}
