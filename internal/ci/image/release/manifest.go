package release

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
)

func (c *Client) headManifest(
	ctx context.Context,
	manifestURL string,
	bearerToken string,
) (int, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, manifestURL, http.NoBody)
	if err != nil {
		slog.Error("release.manifest_request_failed", slog.Any("error", err))

		return 0, nil, fmt.Errorf("create manifest HEAD request: %w", err)
	}

	request.Header.Set(headerAccept, manifestListAcceptHeader)

	if bearerToken != "" {
		request.Header.Set(headerAuthorization, "Bearer "+bearerToken)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		slog.Error("release.manifest_head_request_failed", slog.Any("error", err))

		return 0, nil, fmt.Errorf("send manifest HEAD request: %w", err)
	}

	defer func() { _ = response.Body.Close() }()

	return response.StatusCode, response.Header.Clone(), nil
}
