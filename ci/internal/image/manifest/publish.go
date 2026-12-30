// Package manifest assembles and pushes multi-architecture OCI image indexes
// from per-architecture image digests.
package manifest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/environment"
	"goodkind.io/tack/ci/internal/image/reference"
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
	options := remoteOptions(
		context.Background(),
		nil,
		os.Getenv("GITHUB_ACTOR"),
		os.Getenv("GITHUB_TOKEN"),
	)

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

func fetchArchAddendum(
	repository string,
	arch string,
	digest string,
	options []remote.Option,
) (mutate.IndexAddendum, error) {
	if !reference.IsDigest(digest) {
		digestErr := fmt.Errorf("%w for %s: %q", errInvalidDigest, arch, digest)
		slog.Error(
			"manifest.digest_invalid",
			slog.String("arch", arch),
			slog.Any("error", digestErr),
		)

		return mutate.IndexAddendum{}, digestErr
	}

	ref, err := name.NewDigest(repository+"@"+digest, name.StrictValidation)
	if err != nil {
		slog.Error("manifest.digest_ref_invalid", slog.String("arch", arch), slog.Any("error", err))

		return mutate.IndexAddendum{}, fmt.Errorf("parse %s digest reference: %w", arch, err)
	}

	archPlatform := v1.Platform{OS: "linux", Architecture: arch}
	archOptions := append(append([]remote.Option{}, options...), remote.WithPlatform(archPlatform))

	desc, err := remote.Get(ref, archOptions...)
	if err != nil {
		slog.Error("manifest.fetch_failed", slog.String("arch", arch), slog.Any("error", err))

		return mutate.IndexAddendum{}, fmt.Errorf(
			"fetch %s manifest %s: %w",
			arch,
			ref.String(),
			err,
		)
	}

	img, err := desc.Image()
	if err != nil {
		slog.Error(
			"manifest.image_decode_failed",
			slog.String("arch", arch),
			slog.Any("error", err),
		)

		return mutate.IndexAddendum{}, fmt.Errorf("decode %s image %s: %w", arch, ref.String(), err)
	}

	mediaType, err := img.MediaType()
	if err != nil {
		slog.Error("manifest.media_type_failed", slog.String("arch", arch), slog.Any("error", err))

		return mutate.IndexAddendum{}, fmt.Errorf(
			"read %s media type %s: %w",
			arch,
			ref.String(),
			err,
		)
	}

	descriptor := v1.Descriptor{
		MediaType: mediaType,
		Platform:  &archPlatform,
	}

	return mutate.IndexAddendum{
		Add:        img,
		Descriptor: descriptor,
	}, nil
}

func readTags(path string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		slog.Error(
			"manifest.tag_file_read_failed",
			slog.String("path", path),
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("read tag file %s: %w", path, err)
	}

	var tags []string

	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			tags = append(tags, trimmed)
		}
	}

	if len(tags) == 0 {
		slog.Error("manifest.tags_empty", slog.String("path", path), slog.Any("error", errNoTags))

		return nil, errNoTags
	}

	return tags, nil
}

func readDigests(dir string) (map[string]string, error) {
	digests := make(map[string]string, len(architectures))

	for _, arch := range architectures {
		digestPath := filepath.Join(filepath.Clean(dir), arch+".digest")
		raw, err := os.ReadFile(digestPath)
		if err != nil {
			slog.Error(
				"manifest.digest_read_failed",
				slog.String("arch", arch),
				slog.Any("error", err),
			)

			return nil, fmt.Errorf("read %s digest file: %w", arch, err)
		}

		digest := strings.TrimSpace(string(raw))
		if !reference.IsDigest(digest) {
			digestErr := fmt.Errorf("%w for %s: %q", errInvalidDigest, arch, digest)
			slog.Error(
				"manifest.digest_invalid",
				slog.String("arch", arch),
				slog.Any("error", digestErr),
			)

			return nil, digestErr
		}

		digests[arch] = digest
	}

	return digests, nil
}

func remoteOptions(
	ctx context.Context,
	transport http.RoundTripper,
	username string,
	token string,
) []remote.Option {
	options := []remote.Option{remote.WithContext(ctx)}
	if token != "" {
		options = append(
			options,
			remote.WithAuth(&authn.Basic{
				Username: username,
				Password: token,
			}),
		)
	} else {
		options = append(options, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	}

	if transport != nil {
		options = append(options, remote.WithTransport(transport))
	}

	return options
}
