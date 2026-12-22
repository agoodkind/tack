package charts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/cenkalti/backoff/v7"
	"helm.sh/helm/v4/pkg/registry"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/errdef"
)

const maxPushAttempts = 5

// ORAS reads the manifest by digest to tag it. GHCR can return 404 for
// that read immediately after accepting the manifest.
func retryChartPush(
	ctx context.Context,
	targetRef string,
	push func() (*registry.PushResult, error),
) (*registry.PushResult, error) {
	attempt := func() (*registry.PushResult, error) {
		if err := context.Cause(ctx); err != nil {
			return nil, backoff.Permanent(err)
		}

		result, err := push()
		if err == nil {
			return result, nil
		}

		copyErr, ok := errors.AsType[*oras.CopyError](err)
		if !ok || copyErr.Origin != oras.CopyErrorOriginDestination ||
			copyErr.Op != "Tag" || !errors.Is(copyErr.Err, errdef.ErrNotFound) {
			return nil, backoff.Permanent(err)
		}

		return nil, err
	}
	notify := func(err error, delay time.Duration) {
		slog.InfoContext(
			ctx,
			"charts.tag_retry",
			slog.String("reference", targetRef),
			slog.Duration("delay", delay),
			slog.Any("error", err),
		)
	}

	result, err := backoff.Retry(
		ctx,
		attempt,
		backoff.WithMaxTries(maxPushAttempts),
		backoff.WithNotify(notify),
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"charts.push_failed",
			slog.String("reference", targetRef),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("publish %s: %w", targetRef, err)
	}

	return result, nil
}
