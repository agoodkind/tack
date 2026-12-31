// Package manifest assembles and pushes multi-architecture OCI image indexes
// from per-architecture image digests.
package manifest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/environment"
)

var (
	errNoTags        = errors.New("image manifest requires at least one tag")
	errInvalidDigest = errors.New("invalid architecture image digest")
)

var architectures = []string{"amd64", "arm64"}

// Publish reads image tags and architecture digests from environment variables
// and pushes one multi-architecture OCI index to every declared tag.
//
// Required environment variables are REGISTRY, IMAGE_OWNER, IMAGE_NAME,
// IMAGE_TAG_FILE, and DIGEST_DIRECTORY. Authentication uses GITHUB_ACTOR and
// GITHUB_TOKEN when set, or the default Docker keychain otherwise.
//
// Example error output when IMAGE_TAG_FILE is empty:
//
//	image manifest requires at least one tag
func Publish() error {
	registry, err := environment.Required("REGISTRY")
	if err != nil {
		slog.Error("manifest.env_missing", slog.String("var", "REGISTRY"), slog.Any("error", err))

		return fmt.Errorf("read REGISTRY: %w", err)
	}

	owner, err := environment.Required("IMAGE_OWNER")
	if err != nil {
		slog.Error(
			"manifest.env_missing",
			slog.String("var", "IMAGE_OWNER"),
			slog.Any("error", err),
		)

		return fmt.Errorf("read IMAGE_OWNER: %w", err)
	}

	imageName, err := environment.Required("IMAGE_NAME")
	if err != nil {
		slog.Error("manifest.env_missing", slog.String("var", "IMAGE_NAME"), slog.Any("error", err))

		return fmt.Errorf("read IMAGE_NAME: %w", err)
	}

	tagFile, err := environment.Required("IMAGE_TAG_FILE")
	if err != nil {
		slog.Error(
			"manifest.env_missing",
			slog.String("var", "IMAGE_TAG_FILE"),
			slog.Any("error", err),
		)

		return fmt.Errorf("read IMAGE_TAG_FILE: %w", err)
	}

	digestDir, err := environment.Required("DIGEST_DIRECTORY")
	if err != nil {
		slog.Error(
			"manifest.env_missing",
			slog.String("var", "DIGEST_DIRECTORY"),
			slog.Any("error", err),
		)

		return fmt.Errorf("read DIGEST_DIRECTORY: %w", err)
	}

	tags, err := readTags(tagFile)
	if err != nil {
		return err
	}

	digests, err := readDigests(digestDir)
	if err != nil {
		return err
	}

	repository := registry + "/" + owner + "/" + imageName
	options := registryOptions(context.Background())

	return PublishIndex(context.Background(), repository, tags, digests, options)
}

// PublishIndex fetches each architecture manifest by digest from repository,
// builds a multi-architecture OCI image index, and writes it to every tag.
//
// The function requires at least one tag and valid sha256 digests for amd64
// and arm64.
//
// Example tag input:
//
//	["ghcr.io/agoodkind/tack-server:sha-1234567"]
func PublishIndex(
	ctx context.Context,
	repository string,
	tags []string,
	digests map[string]string,
	options []remote.Option,
) error {
	if len(tags) == 0 {
		slog.Error("manifest.tags_empty", slog.Any("error", errNoTags))

		return errNoTags
	}

	var additions []mutate.IndexAddendum

	for _, arch := range architectures {
		addendum, err := fetchArchAddendum(repository, arch, digests[arch], options)
		if err != nil {
			return err
		}

		additions = append(additions, addendum)
	}

	index := mutate.AppendManifests(empty.Index, additions...)

	for _, rawTag := range tags {
		tagRef, err := name.NewTag(rawTag, name.StrictValidation)
		if err != nil {
			slog.Error("manifest.tag_invalid", slog.String("tag", rawTag), slog.Any("error", err))

			return fmt.Errorf("parse tag %q: %w", rawTag, err)
		}

		if err := remote.WriteIndex(tagRef, index, options...); err != nil {
			slog.Error("manifest.write_failed", slog.String("tag", rawTag), slog.Any("error", err))

			return fmt.Errorf("write index %s: %w", rawTag, err)
		}
	}

	slog.Info(
		"manifest.published",
		slog.String("repository", repository),
		slog.Int("tag_count", len(tags)),
	)
	_ = ctx

	return nil
}
