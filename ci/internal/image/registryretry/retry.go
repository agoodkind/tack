// Package registryretry handles temporary container registry errors.
package registryretry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"syscall"
	"time"

	"github.com/cenkalti/backoff/v7"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

const maxAttempts = 5

type temporaryError interface {
	error
	Temporary() bool
}

// Options limits each registry call to one attempt.
//
// [Do] controls retries for both HTTP requests and manifest uploads.
//
// For example, a single attempt uses this backoff setting:
//
//	remote.Backoff{Steps: 1}
func Options(ctx context.Context, options []remote.Option) []remote.Option {
	return append(
		slices.Clip(options),
		remote.WithContext(ctx),
		remote.WithRetryBackoff(remote.Backoff{Steps: 1}),
	)
}

// Do retries an image lookup or manifest upload.
//
// Callers supply the delay between attempts and use [Options] to limit
// each registry call to one attempt.
//
// For example, a failed upload can return this error:
//
//	registry request for ghcr.io/agoodkind/tack-ops:main: context canceled
func Do[T *remote.Descriptor | *v1.Descriptor | struct{}](
	ctx context.Context,
	ref name.Reference,
	delay backoff.BackOff,
	operation backoff.Operation[T],
) (T, error) {
	attempt := func() (T, error) {
		if err := context.Cause(ctx); err != nil {
			var zero T

			return zero, backoff.Permanent(err)
		}

		value, err := operation()
		if err != nil && !retryable(err) {
			return value, backoff.Permanent(err)
		}

		return value, err
	}

	notify := func(err error, wait time.Duration) {
		slog.InfoContext(
			ctx,
			"registry.retry",
			slog.String("reference", ref.Name()),
			slog.Duration("delay", wait),
			slog.Any("error", err),
		)
	}

	result, err := backoff.Retry(
		ctx,
		attempt,
		backoff.WithBackOff(delay),
		backoff.WithMaxTries(maxAttempts),
		backoff.WithNotify(notify),
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"registry.request_failed",
			slog.String("reference", ref.Name()),
			slog.Any("error", err),
		)

		return result, fmt.Errorf("registry request for %s: %w", ref.Name(), err)
	}

	return result, nil
}

func retryable(err error) bool {
	if response, ok := errors.AsType[*transport.Error](err); ok {
		switch response.StatusCode {
		case http.StatusBadRequest:
			return missingBlobs(response.Errors)
		case http.StatusNotFound, http.StatusTooManyRequests:
			return true
		default:
			return response.StatusCode >= http.StatusInternalServerError &&
				response.StatusCode < 600
		}
	}

	return temporaryNetworkError(err)
}

func temporaryNetworkError(err error) bool {
	if network, ok := errors.AsType[temporaryError](err); ok && network.Temporary() {
		return true
	}

	if network, ok := errors.AsType[net.Error](err); ok && network.Timeout() {
		return true
	}

	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, net.ErrClosed)
}

// GHCR can reject a manifest before it recognizes new blobs.
func missingBlobs(diagnostics []transport.Diagnostic) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code != transport.ManifestBlobUnknownErrorCode &&
			diagnostic.Code != transport.BlobUnknownErrorCode {
			return false
		}
	}

	return len(diagnostics) > 0
}
