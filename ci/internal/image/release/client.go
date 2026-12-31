// Package release resolves immutable multi-architecture container image
// digests from an OCI registry for Tack releases.
package release

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/cenkalti/backoff/v7"
	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/reference"
	"goodkind.io/tack/ci/internal/image/registryretry"
)

var (
	errInvalidImageRepository = errors.New(
		"image repository must include registry host and repository path",
	)
	errUnexpectedMediaType = errors.New(
		"registry did not return a multi-architecture manifest list",
	)
	errInvalidDigest = errors.New(
		"registry did not return a valid SHA-256 manifest digest",
	)
)

// Client queries an OCI registry through go-containerregistry to resolve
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
	transport  http.RoundTripper
	auth       authn.Authenticator
	newBackOff func() backoff.BackOff
}

// NewClient returns a [Client] configured with an optional HTTP transport
// and registry credentials.
//
// When transport is nil, NewClient uses go-containerregistry's default
// transport. When token is non-empty, NewClient authenticates registry
// requests with HTTP Basic credentials; otherwise it uses anonymous access.
//
//	"registry-reader"
func NewClient(transport http.RoundTripper, username, token string) *Client {
	authenticator := authn.Anonymous
	if token != "" {
		authenticator = &authn.Basic{
			Username: username,
			Password: token,
		}
	}

	return &Client{
		transport:  transport,
		auth:       authenticator,
		newBackOff: func() backoff.BackOff { return backoff.NewExponentialBackOff() },
	}
}

// ResolveDigest fetches the immutable multi-architecture manifest list
// digest for imageRepository at tag.
//
// ResolveDigest sends a registry HEAD request through go-containerregistry,
// verifies the returned descriptor is an OCI Image Index or Docker Manifest
// List, and validates its digest as a lowercase sha256 digest.
//
//	sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
func (c *Client) ResolveDigest(
	ctx context.Context,
	imageRepository string,
	tag string,
) (string, error) {
	trimmedRepository := strings.TrimSpace(imageRepository)
	if trimmedRepository == "" ||
		!strings.Contains(trimmedRepository, "/") ||
		strings.HasSuffix(trimmedRepository, "/") {
		slog.Error(
			"release.image_repository_rejected",
			slog.String("repository", imageRepository),
			slog.Any("error", errInvalidImageRepository),
		)

		return "", errInvalidImageRepository
	}

	tagReference, err := name.NewTag(trimmedRepository+":"+tag, name.StrictValidation)
	if err != nil {
		slog.Error(
			"release.image_reference_invalid",
			slog.String("repository", trimmedRepository),
			slog.Any("error", err),
		)

		return "", fmt.Errorf("parse image reference %s:%s: %w", trimmedRepository, tag, err)
	}

	options := []remote.Option{
		remote.WithAuth(c.auth),
	}
	if c.transport != nil {
		options = append(options, remote.WithTransport(c.transport))
	}

	options = registryretry.Options(ctx, options)
	descriptor, err := registryretry.Do(
		ctx,
		tagReference,
		c.newBackOff(),
		func() (*v1.Descriptor, error) {
			return remote.Head(tagReference, options...)
		},
	)
	if err != nil {
		slog.Error(
			"release.manifest_head_failed",
			slog.String("repository", tagReference.RepositoryStr()),
			slog.Any("error", err),
		)

		return "", fmt.Errorf("inspect %s:%s: %w", trimmedRepository, tag, err)
	}

	if !descriptor.MediaType.IsIndex() {
		mediaErr := fmt.Errorf(
			"inspect %s:%s: %w (%q)",
			trimmedRepository,
			tag,
			errUnexpectedMediaType,
			descriptor.MediaType,
		)
		slog.Error(
			"release.manifest_media_type_rejected",
			slog.String("repository", tagReference.RepositoryStr()),
			slog.String("media_type", string(descriptor.MediaType)),
			slog.Any("error", mediaErr),
		)

		return "", mediaErr
	}

	digest := descriptor.Digest.String()
	if !reference.IsDigest(digest) {
		digestErr := fmt.Errorf(
			"inspect %s:%s: %w (%q)",
			trimmedRepository,
			tag,
			errInvalidDigest,
			digest,
		)
		slog.Error(
			"release.manifest_digest_rejected",
			slog.String("repository", tagReference.RepositoryStr()),
			slog.Any("error", digestErr),
		)

		return "", digestErr
	}

	slog.Info(
		"release.digest_resolved",
		slog.String("repository", tagReference.RepositoryStr()),
		slog.String("digest", digest),
	)

	return digest, nil
}
