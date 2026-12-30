package search

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/telemetry"
)

// ServerVersion reads the OpenSearch distribution and version from the
// typed API.
//
// The result contains the server version string.
//
//	"3.0.0"
func (a *Adapter) ServerVersion(ctx context.Context) (string, error) {
	info, err := a.api.Info(ctx, nil)
	if err != nil {
		wrapped := fmt.Errorf("read OpenSearch server version: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.server.version_failed",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	if info.Version.Distribution != "opensearch" || info.Version.Number == "" {
		wrapped := &searchError{
			message: fmt.Sprintf(
				"unexpected search distribution %q version %q",
				info.Version.Distribution,
				info.Version.Number,
			),
		}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.server.version_invalid",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	return info.Version.Number, nil
}
