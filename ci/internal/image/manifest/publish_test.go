package manifest_test

import (
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/manifest"
)

func TestPublishIndexWritesMultiArchManifest(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(registry.New())
	t.Cleanup(server.Close)

	parsedURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse registry URL: %v", err)
	}

	repo := parsedURL.Host + "/agoodkind/tack-server"
	digests := make(map[string]string, 2)
	options := []remote.Option{remote.WithTransport(server.Client().Transport)}

	for _, arch := range []string{"amd64", "arm64"} {
		img, randErr := random.Image(64, 1)
		if randErr != nil {
			t.Fatalf("random image %s: %v", arch, randErr)
		}

		digest, digErr := img.Digest()
		if digErr != nil {
			t.Fatalf("digest %s: %v", arch, digErr)
		}

		ref, refErr := name.NewDigest(repo+"@"+digest.String(), name.StrictValidation)
		if refErr != nil {
			t.Fatalf("digest ref %s: %v", arch, refErr)
		}

		if writeErr := remote.Write(ref, img, options...); writeErr != nil {
			t.Fatalf("seed %s image: %v", arch, writeErr)
		}

		digests[arch] = digest.String()
	}

	tag := repo + ":sha-1234567"
	if err := manifest.PublishIndex(
		t.Context(),
		repo,
		[]string{tag},
		digests,
		options,
	); err != nil {
		t.Fatalf("PublishIndex failed: %v", err)
	}

	tagRef, err := name.NewTag(tag, name.StrictValidation)
	if err != nil {
		t.Fatalf("parse published tag: %v", err)
	}

	idx, err := remote.Index(tagRef, options...)
	if err != nil {
		t.Fatalf("read published index: %v", err)
	}

	idxManifest, err := idx.IndexManifest()
	if err != nil {
		t.Fatalf("index manifest: %v", err)
	}

	if len(idxManifest.Manifests) != 2 {
		t.Fatalf("manifest count = %d, want 2", len(idxManifest.Manifests))
	}
}

func TestPublishIndexFromPerArchOCIIndexes(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(registry.New())
	t.Cleanup(server.Close)

	parsedURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse registry URL: %v", err)
	}

	repo := parsedURL.Host + "/agoodkind/tack-server"
	digests := make(map[string]string, 2)
	options := []remote.Option{remote.WithTransport(server.Client().Transport)}

	for _, arch := range []string{"amd64", "arm64"} {
		img, randErr := random.Image(64, 1)
		if randErr != nil {
			t.Fatalf("random image %s: %v", arch, randErr)
		}

		perArchIndex := mutate.AppendManifests(
			empty.Index,
			mutate.IndexAddendum{
				Add: img,
				Descriptor: v1.Descriptor{
					Platform: &v1.Platform{OS: "linux", Architecture: arch},
				},
			},
		)

		digest, digErr := perArchIndex.Digest()
		if digErr != nil {
			t.Fatalf("index digest %s: %v", arch, digErr)
		}

		ref, refErr := name.NewDigest(repo+"@"+digest.String(), name.StrictValidation)
		if refErr != nil {
			t.Fatalf("digest ref %s: %v", arch, refErr)
		}

		if writeErr := remote.WriteIndex(ref, perArchIndex, options...); writeErr != nil {
			t.Fatalf("seed %s index: %v", arch, writeErr)
		}

		digests[arch] = digest.String()
	}

	tag := repo + ":sha-index"
	if err := manifest.PublishIndex(
		t.Context(),
		repo,
		[]string{tag},
		digests,
		options,
	); err != nil {
		t.Fatalf("PublishIndex from per-arch OCI indexes failed: %v", err)
	}

	tagRef, err := name.NewTag(tag, name.StrictValidation)
	if err != nil {
		t.Fatalf("parse published tag: %v", err)
	}

	idx, err := remote.Index(tagRef, options...)
	if err != nil {
		t.Fatalf("read published index: %v", err)
	}

	idxManifest, err := idx.IndexManifest()
	if err != nil {
		t.Fatalf("index manifest: %v", err)
	}

	if len(idxManifest.Manifests) != 2 {
		t.Fatalf("manifest count = %d, want 2", len(idxManifest.Manifests))
	}

	for _, desc := range idxManifest.Manifests {
		if desc.MediaType.IsIndex() {
			t.Fatalf(
				"child descriptor for %v has index media type %s",
				desc.Platform,
				desc.MediaType,
			)
		}
	}
}

func TestPublishIndexRejectsEmptyTags(t *testing.T) {
	t.Parallel()
	err := manifest.PublishIndex(t.Context(), "ghcr.io/agoodkind/tack-server", nil, nil, nil)
	if err == nil {
		t.Fatal("PublishIndex with empty tags returned nil")
	}
}
