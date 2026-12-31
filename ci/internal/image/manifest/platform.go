package manifest

import (
	"fmt"
	"log/slog"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/reference"
)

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
