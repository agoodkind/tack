package reference

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/internal/ci/image/environment"
)

const (
	registryKey        = "REGISTRY"
	registryOwnerKey   = "GITHUB_REPOSITORY_OWNER"
	revisionKey        = "GITHUB_SHA"
	protectedMainKey   = "TACK_MAIN_SHA"
	serverImage        = "tack-server"
	auditConsumerImage = "tack-audit-consumer"
	latestTag          = "latest"
	publishedOutput    = "published=%t\n"
	commitExpression   = `^[0-9a-f]{40}$`
	errInvalidCommit   = imageError(
		"latest publication requires full commit IDs in " + revisionKey + " and " + protectedMainKey,
	)
)

var commitPattern = regexp.MustCompile(commitExpression)

type latestInputs struct {
	registry, owner, commit, mainCommit string
}

type imagePublication struct {
	destination name.Tag
	index       v1.ImageIndex
}

// PublishLatest updates both Tack image tags for a build from protected main.
//
// It verifies both commit tags before writing latest. A run for an older
// commit leaves both tags unchanged.
//
// A run that updates both tags writes this output:
//
//	published=true
func PublishLatest(ctx context.Context, output io.Writer) error {
	var inputs latestInputs
	for _, field := range []struct {
		key         string
		destination *string
	}{
		{registryKey, &inputs.registry},
		{registryOwnerKey, &inputs.owner},
		{revisionKey, &inputs.commit},
		{protectedMainKey, &inputs.mainCommit},
	} {
		value, err := environment.Required(field.key)
		if err != nil || value == "" {
			if err == nil {
				err = environment.ErrUnset
			}

			return &os.PathError{Op: "read latest publication input", Path: field.key, Err: err}
		}

		*field.destination = value
	}

	if !commitPattern.MatchString(inputs.commit) || !commitPattern.MatchString(inputs.mainCommit) {
		return errInvalidCommit
	}

	current := inputs.commit == inputs.mainCommit
	if current {
		if err := publishIndexes(ctx, inputs); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintf(output, publishedOutput, current); err != nil {
		return &os.PathError{Op: "write latest publication result", Path: "stdout", Err: err}
	}

	return nil
}

func publishIndexes(ctx context.Context, inputs latestInputs) error {
	options := []remote.Option{
		remote.WithContext(ctx),
		remote.WithAuthFromKeychain(authn.DefaultKeychain),
	}
	images := []string{serverImage, auditConsumerImage}
	pending := make([]imagePublication, 0, len(images))

	for _, image := range images {
		repository, err := name.NewRepository(
			inputs.registry+"/"+inputs.owner+"/"+image,
			name.StrictValidation,
		)
		if err != nil {
			return publicationFailure(ctx, "parse image repository", image, err)
		}

		source := repository.Tag(inputs.commit)
		descriptor, err := remote.Get(source, options...)
		if err != nil {
			return publicationFailure(ctx, "read image index", source.Name(), err)
		}

		index, err := descriptor.ImageIndex()
		if err != nil {
			return publicationFailure(ctx, "load image index", source.Name(), err)
		}

		pending = append(
			pending,
			imagePublication{destination: repository.Tag(latestTag), index: index},
		)
	}

	for _, publication := range pending {
		if err := remote.Tag(publication.destination, publication.index, options...); err != nil {
			return publicationFailure(ctx, "write latest tag", publication.destination.Name(), err)
		}
	}

	return nil
}

func publicationFailure(ctx context.Context, operation, reference string, err error) error {
	slog.ErrorContext(
		ctx,
		"reference.publication_failed",
		slog.String("operation", operation),
		slog.String("reference", reference),
		slog.Any("err", err),
	)

	return fmt.Errorf("%s %s: %w", operation, reference, err)
}
