package manifest

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cenkalti/backoff/v7"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"
)

func TestPublishPreservesProvenanceAfterRegistryDelay(t *testing.T) {
	t.Parallel()

	handler := registry.New()
	var writes atomic.Int32
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/manifests/release") &&
				writes.Add(1) == 1 {
				http.Error(
					w,
					`{"errors":[{"code":"MANIFEST_BLOB_UNKNOWN"}]}`,
					http.StatusBadRequest,
				)

				return
			}

			handler.ServeHTTP(w, r)
		}),
	)
	t.Cleanup(server.Close)

	repo := server.Listener.Addr().String() + "/agoodkind/tack-ops"
	tag, err := name.NewTag(repo + ":release")
	if err != nil {
		t.Fatal(err)
	}

	digests := make(map[string]string)
	var want []v1.Descriptor

	for _, arch := range []string{"amd64", "arm64"} {
		digest, descriptors := seedBuild(t, tag.Context(), arch)
		digests[arch] = digest
		want = append(want, descriptors...)
	}

	err = publishIndex(
		t.Context(),
		repo,
		[]string{tag.Name()},
		digests,
		nil,
		&backoff.ZeroBackOff{},
	)
	if err != nil {
		t.Fatal(err)
	}

	if writes.Load() != 2 {
		t.Fatalf("got %d index writes, want 2", writes.Load())
	}

	index, err := remote.Index(tag)
	if err != nil {
		t.Fatal(err)
	}

	result, err := index.IndexManifest()
	if err != nil {
		t.Fatal(err)
	}

	if result.MediaType != types.OCIImageIndex || !reflect.DeepEqual(result.Manifests, want) {
		t.Fatalf("published %v, want OCI index with %v", result, want)
	}
}

func seedBuild(t *testing.T, repo name.Repository, arch string) (string, []v1.Descriptor) {
	t.Helper()

	image, err := random.Image(64, 1)
	if err != nil {
		t.Fatal(err)
	}

	subject, err := image.Digest()
	if err != nil {
		t.Fatal(err)
	}

	provenance := func(digest string) mutate.IndexAddendum {
		record, recordErr := random.Image(64, 1)
		if recordErr != nil {
			t.Fatal(recordErr)
		}

		return mutate.IndexAddendum{
			Add: record,
			Descriptor: v1.Descriptor{
				Platform: &v1.Platform{OS: "unknown", Architecture: "unknown"},
				Annotations: map[string]string{
					"vnd.docker.reference.type":   "attestation-manifest",
					"vnd.docker.reference.digest": digest,
				},
			},
		}
	}

	index := mutate.AppendManifests(
		mutate.IndexMediaType(empty.Index, types.OCIImageIndex),
		provenance(subject.String()),
		provenance("sha256:"+strings.Repeat("a", 64)),
		mutate.IndexAddendum{
			Add:        image,
			Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: arch}},
		},
	)

	digest, err := index.Digest()
	if err != nil {
		t.Fatal(err)
	}

	if err := remote.WriteIndex(repo.Digest(digest.String()), index); err != nil {
		t.Fatal(err)
	}

	manifest, err := index.IndexManifest()
	if err != nil {
		t.Fatal(err)
	}

	return digest.String(), []v1.Descriptor{manifest.Manifests[2], manifest.Manifests[0]}
}
