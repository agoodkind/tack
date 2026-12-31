package manifest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/google/go-containerregistry/pkg/name"
	"go.yaml.in/yaml/v3"

	"goodkind.io/tack/ci/internal/image/environment"
	"goodkind.io/tack/ci/internal/image/reference"
)

var errEmptyBuild = errors.New("compose must define at least one image")

type bakeResult struct {
	Digest string `json:"containerimage.digest"`
}

// PublishBake publishes one index per Compose service.
//
// It checks every platform digest before writing any tag.
//
//	ghcr.io/agoodkind/tack-server:main
func PublishBake() error {
	file, err := environment.Required("COMPOSE_FILE")
	if err != nil {
		return &os.PathError{Op: "read Compose file path", Path: "COMPOSE_FILE", Err: err}
	}

	directory, err := environment.Required("DIGEST_DIRECTORY")
	if err != nil {
		return &os.PathError{Op: "read digest directory", Path: "DIGEST_DIRECTORY", Err: err}
	}

	images, err := bakeDigests(file, directory)
	if err != nil {
		return err
	}

	ctx := context.Background()
	options := registryOptions(ctx)

	for _, service := range slices.Sorted(maps.Keys(images)) {
		tags, err := reference.Tags(service)
		if err != nil {
			return &os.PathError{Op: "resolve image tags", Path: service, Err: err}
		}

		tag, err := name.NewTag(tags[0], name.StrictValidation)
		if err != nil {
			slog.Error("manifest.tag_invalid", slog.String("tag", tags[0]), slog.Any("err", err))

			return fmt.Errorf("parse release tag for %s: %w", service, err)
		}

		if err := PublishIndex(
			ctx,
			tag.Context().Name(),
			tags,
			images[service],
			options,
		); err != nil {
			return err
		}
	}

	return nil
}

func bakeDigests(file, directory string) (map[string]map[string]string, error) {
	data, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		return nil, &os.PathError{Op: "read Compose file", Path: file, Err: err}
	}

	var compose struct {
		Services map[string]yaml.Node `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		slog.Error("manifest.compose_invalid", slog.String("path", file), slog.Any("err", err))

		return nil, fmt.Errorf("read images from %s: %w", file, err)
	}

	if len(compose.Services) == 0 {
		return nil, errEmptyBuild
	}

	images := make(map[string]map[string]string, len(compose.Services))
	for service := range compose.Services {
		images[service] = make(map[string]string, len(architectures))
	}

	for _, arch := range architectures {
		path := filepath.Join(directory, arch+".json")
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, &os.PathError{Op: "read Bake metadata", Path: path, Err: err}
		}

		var results map[string]bakeResult
		if err := json.Unmarshal(raw, &results); err != nil {
			slog.Error("manifest.bake_invalid", slog.String("path", path), slog.Any("err", err))

			return nil, fmt.Errorf("decode Bake metadata %s: %w", path, err)
		}

		for service, digests := range images {
			digest := results[service].Digest
			if !reference.IsDigest(digest) {
				slog.Error(
					"manifest.digest_invalid",
					slog.String("image", service),
					slog.String("arch", arch),
					slog.Any("err", errInvalidDigest),
				)

				return nil, fmt.Errorf("%w for %s on %s", errInvalidDigest, service, arch)
			}

			digests[arch] = digest
		}
	}

	return images, nil
}
