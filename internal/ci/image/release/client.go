// Package release resolves immutable multi-architecture container image
// digests from an OCI registry for Tack releases.
package release

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"goodkind.io/tack/internal/ci/image/reference"
)

const (
	defaultRequestTimeout = 30 * time.Second
	headerAccept          = "Accept"
	headerAuthorization   = "Authorization"
	headerContentType     = "Content-Type"
	headerContentDigest   = "Docker-Content-Digest"
	headerWWWAuthenticate = "WWW-Authenticate"
)

var (
	errUnexpectedStatus    = errors.New("registry returned unexpected HTTP status")
	errUnexpectedMediaType = errors.New(
		"registry did not return a multi-architecture manifest list",
	)
	errInvalidDigest = errors.New("registry did not return a valid SHA-256 manifest digest")
)

// Client queries an OCI Distribution v2 registry to resolve
// multi-architecture manifest list digests.
//
// Create a client with [NewClient] and call [Client.ResolveDigest] for each
// published image repository:
//
//	client := release.NewClient(nil, actor, token)
//	digest, err := client.ResolveDigest(ctx, serverImage, commitSHA)
//	if err != nil {
//		return err
//	}
//	output := "server_digest=" + digest + "\n"
type Client struct {
	httpClient *http.Client
	username   string
	token      string
}

// NewClient returns a [Client] configured with httpClient and optional
// registry credentials used during Bearer token exchange.
//
// When httpClient is nil, NewClient creates an [http.Client] with a
// 30-second timeout. When token is non-empty, NewClient attaches HTTP Basic
// authentication to same-host Bearer token requests.
//
//	client := release.NewClient(server.Client(), actor, token)
//	digest, err := client.ResolveDigest(ctx, serverImage, commitSHA)
//	if err != nil {
//		return err
//	}
//	slog.Info("resolved", slog.String("digest", digest))
func NewClient(httpClient *http.Client, username, token string) *Client {
	client := httpClient
	if client == nil {
		client = &http.Client{Timeout: defaultRequestTimeout}
	}

	return &Client{
		httpClient: client,
		username:   username,
		token:      token,
	}
}

// ResolveDigest fetches the immutable multi-architecture manifest list
// digest for imageRepository at tag.
//
// ResolveDigest sends a HEAD request for OCI Image Index and Docker
// Manifest List media types, exchanges a Bearer token when the registry
// responds with HTTP 401, verifies the returned Content-Type is a manifest
// list, and validates Docker-Content-Digest as a lowercase sha256 digest.
//
//	digest, err := client.ResolveDigest(ctx, serverImage, commitSHA)
//	if err != nil {
//		return fmt.Errorf("resolve server digest: %w", err)
//	}
//	return writeOutput("server_digest=" + digest + "\n")
func (c *Client) ResolveDigest(
	ctx context.Context,
	imageRepository string,
	tag string,
) (string, error) {
	parsed, err := parseImageRepository(imageRepository)
	if err != nil {
		return "", err
	}

	manifestURL := parsed.baseURL.ResolveReference(&url.URL{
		Path: "/v2/" + parsed.repository + "/manifests/" + url.PathEscape(tag),
	}).String()

	statusCode, headers, err := c.headManifest(ctx, manifestURL, "")
	if err != nil {
		return "", err
	}

	if statusCode == http.StatusUnauthorized {
		bearerToken, tokenErr := c.exchangeBearerToken(
			ctx,
			parsed.baseURL,
			headers.Get(headerWWWAuthenticate),
		)
		if tokenErr != nil {
			return "", tokenErr
		}

		statusCode, headers, err = c.headManifest(ctx, manifestURL, bearerToken)
		if err != nil {
			return "", err
		}
	}

	if statusCode != http.StatusOK {
		statusErr := fmt.Errorf(
			"inspect %s:%s: %w (%d)",
			imageRepository,
			tag,
			errUnexpectedStatus,
			statusCode,
		)
		slog.Error(
			"release.manifest_head_failed",
			slog.String("repository", parsed.repository),
			slog.Int("status_code", statusCode),
			slog.Any("error", statusErr),
		)

		return "", statusErr
	}

	contentType := headers.Get(headerContentType)
	if !isManifestListMediaType(contentType) {
		mediaErr := fmt.Errorf(
			"inspect %s:%s: %w (%q)",
			imageRepository,
			tag,
			errUnexpectedMediaType,
			contentType,
		)
		slog.Error(
			"release.manifest_media_type_rejected",
			slog.String("repository", parsed.repository),
			slog.String("content_type", contentType),
			slog.Any("error", mediaErr),
		)

		return "", mediaErr
	}

	digest := headers.Get(headerContentDigest)
	if !reference.IsDigest(digest) {
		digestErr := fmt.Errorf(
			"inspect %s:%s: %w (%q)",
			imageRepository,
			tag,
			errInvalidDigest,
			digest,
		)
		slog.Error(
			"release.manifest_digest_rejected",
			slog.String("repository", parsed.repository),
			slog.Any("error", digestErr),
		)

		return "", digestErr
	}

	slog.Info(
		"release.digest_resolved",
		slog.String("repository", parsed.repository),
		slog.String("digest", digest),
	)

	return digest, nil
}
