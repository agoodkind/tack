package release_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"goodkind.io/tack/internal/ci/image/release"
)

const (
	testCommitSHA = "0123456789abcdef0123456789abcdef01234567"
	testActor     = "octocat"
	testToken     = "ghs_test_secret"
)

func pushMultiArchIndex(
	t *testing.T,
	registryHost string,
	repository string,
	tag string,
	mediaType types.MediaType,
) string {
	t.Helper()

	amd64Image, err := random.Image(64, 1)
	if err != nil {
		t.Fatalf("create amd64 test image: %v", err)
	}

	arm64Image, err := random.Image(64, 1)
	if err != nil {
		t.Fatalf("create arm64 test image: %v", err)
	}

	index := mutate.AppendManifests(
		mutate.IndexMediaType(empty.Index, mediaType),
		mutate.IndexAddendum{
			Add: amd64Image,
			Platform: &v1.Platform{
				Architecture: "amd64",
				OS:           "linux",
			},
		},
		mutate.IndexAddendum{
			Add: arm64Image,
			Platform: &v1.Platform{
				Architecture: "arm64",
				OS:           "linux",
			},
		},
	)

	tagReference, err := name.NewTag(registryHost + "/" + repository + ":" + tag)
	if err != nil {
		t.Fatalf("parse test tag: %v", err)
	}

	if err := remote.WriteIndex(tagReference, index); err != nil {
		t.Fatalf("push test index: %v", err)
	}

	digest, err := index.Digest()
	if err != nil {
		t.Fatalf("compute index digest: %v", err)
	}

	return digest.String()
}

func TestResolveDigestMultiArchIndexes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		mediaType types.MediaType
	}{
		{"OCI image index", types.OCIImageIndex},
		{"Docker manifest list", types.DockerManifestList},
	}

	for _, testCase := range cases {
		t.Run(
			testCase.name,
			func(t *testing.T) {
				t.Parallel()

				registryHandler := registry.New()
				var requireAuth bool

				server := httptest.NewServer(
					http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
						if requireAuth {
							user, pass, ok := request.BasicAuth()
							if !ok || user != testActor || pass != testToken {
								writer.Header().Set("WWW-Authenticate", `Basic realm="test"`)
								writer.WriteHeader(http.StatusUnauthorized)

								return
							}
						}

						registryHandler.ServeHTTP(writer, request)
					}),
				)
				defer server.Close()

				registryHost := server.Listener.Addr().String()
				wantDigest := pushMultiArchIndex(
					t,
					registryHost,
					"agoodkind/tack-server",
					testCommitSHA,
					testCase.mediaType,
				)

				requireAuth = true
				client := release.NewClient(server.Client().Transport, testActor, testToken)

				gotDigest, err := client.ResolveDigest(
					t.Context(),
					registryHost+"/agoodkind/tack-server",
					testCommitSHA,
				)
				if err != nil {
					t.Fatalf("ResolveDigest() error = %v", err)
				}

				if gotDigest != wantDigest {
					t.Fatalf("ResolveDigest() = %q, want %q", gotDigest, wantDigest)
				}
			},
		)
	}
}

func TestResolveDigestRejectsSingleArchImage(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(registry.New())
	defer server.Close()

	registryHost := server.Listener.Addr().String()

	singleImage, err := random.Image(64, 1)
	if err != nil {
		t.Fatalf("create single-arch test image: %v", err)
	}

	tagReference, err := name.NewTag(registryHost + "/agoodkind/tack-server:" + testCommitSHA)
	if err != nil {
		t.Fatalf("parse test tag: %v", err)
	}

	if err := remote.Write(tagReference, singleImage); err != nil {
		t.Fatalf("push single-arch image: %v", err)
	}

	client := release.NewClient(server.Client().Transport, "", "")

	if _, err := client.ResolveDigest(
		t.Context(),
		registryHost+"/agoodkind/tack-server",
		testCommitSHA,
	); err == nil {
		t.Fatal("ResolveDigest() accepted a single-architecture image, want error")
	}
}

func TestResolveDigestRejectsMissingTagAndInvalidRepository(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(registry.New())
	defer server.Close()

	registryHost := server.Listener.Addr().String()
	client := release.NewClient(server.Client().Transport, "", "")

	if _, err := client.ResolveDigest(
		t.Context(),
		registryHost+"/agoodkind/tack-server",
		testCommitSHA,
	); err == nil {
		t.Fatal("ResolveDigest() succeeded for missing tag, want error")
	}

	for _, repository := range []string{"", "ghcr.io", "ghcr.io/", "ghcr.io/owner/"} {
		if _, err := client.ResolveDigest(t.Context(), repository, testCommitSHA); err == nil {
			t.Fatalf("ResolveDigest(%q) succeeded, want error", repository)
		}
	}
}
