package manifest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/cenkalti/backoff/v7"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/reference"
	"goodkind.io/tack/ci/internal/image/registryretry"
)

const (
	referenceType   = "vnd.docker.reference.type"
	referenceDigest = "vnd.docker.reference.digest"
	attestation     = "attestation-manifest"
)

var errPlatform = errors.New("expected exactly one image for platform")

func fetchPlatform(
	ctx context.Context,
	repository string,
	arch string,
	digest string,
	options []remote.Option,
	delay backoff.BackOff,
) ([]v1.Descriptor, error) {
	if !reference.IsDigest(digest) {
		slog.ErrorContext(
			ctx,
			"manifest.digest_invalid",
			slog.Any("err", errInvalidDigest),
			slog.String("arch", arch),
			slog.String("digest", digest),
		)

		return nil, fmt.Errorf("%w for %s: %q", errInvalidDigest, arch, digest)
	}

	ref, err := name.NewDigest(repository+"@"+digest, name.StrictValidation)
	if err != nil {
		return nil, fmt.Errorf("parse %s digest reference: %w", arch, err)
	}

	result, err := registryretry.Do(
		ctx,
		ref,
		delay,
		func() (*remote.Descriptor, error) {
			return remote.Get(ref, options...)
		},
	)
	if err != nil {
		return nil, fmt.Errorf("fetch %s manifest %s: %w", arch, ref.Name(), err)
	}

	platform := v1.Platform{OS: "linux", Architecture: arch}
	if result.MediaType.IsImage() {
		image := result.Descriptor
		image.Platform = &platform

		return []v1.Descriptor{image}, nil
	}

	if !result.MediaType.IsIndex() {
		return nil, fmt.Errorf(
			"%w %s in %s, got %s",
			errPlatform,
			platform.String(),
			ref.Name(),
			result.MediaType,
		)
	}

	index, err := v1.ParseIndexManifest(bytes.NewReader(result.Manifest))
	if err != nil {
		return nil, fmt.Errorf("decode %s index %s: %w", arch, ref.Name(), err)
	}

	descriptors, err := platformDescriptors(index.Manifests, platform)
	if err != nil {
		return nil, fmt.Errorf("read index %s: %w", ref.Name(), err)
	}

	return descriptors, nil
}

// BuildKit links attestations to images by digest, regardless of order.
func platformDescriptors(entries []v1.Descriptor, platform v1.Platform) ([]v1.Descriptor, error) {
	var selected []v1.Descriptor

	for _, entry := range entries {
		if entry.MediaType.IsImage() && entry.Platform != nil &&
			entry.Platform.Satisfies(platform) && entry.Annotations[referenceType] != attestation {
			selected = append(selected, entry)
		}
	}

	if len(selected) != 1 {
		slog.Error(
			"manifest.platform_invalid",
			slog.Any("err", errPlatform),
			slog.String("platform", platform.String()),
			slog.Int("count", len(selected)),
		)

		return nil, fmt.Errorf("%w %s, found %d", errPlatform, platform.String(), len(selected))
	}

	digest := selected[0].Digest.String()

	for _, entry := range entries {
		if entry.MediaType.IsImage() && entry.Annotations[referenceType] == attestation &&
			entry.Annotations[referenceDigest] == digest {
			selected = append(selected, entry)
		}
	}

	return selected, nil
}
