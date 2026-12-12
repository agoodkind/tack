package release_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"goodkind.io/tack/internal/ci/image/release"
)

func TestResolveDigestRejectsInvalidResponses(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		handler func(serverURL string) http.HandlerFunc
	}{
		{
			name: "invalid digest header",
			handler: func(string) http.HandlerFunc {
				return func(writer http.ResponseWriter, _ *http.Request) {
					writer.Header().Set("Content-Type", ociIndexMediaType)
					writer.Header().Set("Docker-Content-Digest", "sha256:not-a-valid-digest")
					writer.WriteHeader(http.StatusOK)
				}
			},
		},
		{
			name: "missing digest header",
			handler: func(string) http.HandlerFunc {
				return func(writer http.ResponseWriter, _ *http.Request) {
					writer.Header().Set("Content-Type", ociIndexMediaType)
					writer.WriteHeader(http.StatusOK)
				}
			},
		},
		{
			name: "single architecture manifest media type",
			handler: func(string) http.HandlerFunc {
				return func(writer http.ResponseWriter, _ *http.Request) {
					writer.Header().Set(
						"Content-Type",
						"application/vnd.oci.image.manifest.v1+json",
					)
					writer.Header().Set("Docker-Content-Digest", testDigest("d4"))
					writer.WriteHeader(http.StatusOK)
				}
			},
		},
		{
			name: "manifest not found",
			handler: func(string) http.HandlerFunc {
				return func(writer http.ResponseWriter, _ *http.Request) {
					writer.WriteHeader(http.StatusNotFound)
				}
			},
		},
		{
			name: "token endpoint forbidden",
			handler: func(serverURL string) http.HandlerFunc {
				return func(writer http.ResponseWriter, request *http.Request) {
					if request.URL.Path == "/token" {
						writer.WriteHeader(http.StatusForbidden)

						return
					}

					writer.Header().Set("WWW-Authenticate", `Bearer realm="`+serverURL+`/token"`)
					writer.WriteHeader(http.StatusUnauthorized)
				}
			},
		},
		{
			name: "empty token response",
			handler: func(serverURL string) http.HandlerFunc {
				return func(writer http.ResponseWriter, request *http.Request) {
					if request.URL.Path == "/token" {
						writer.Header().Set("Content-Type", "application/json")
						_, _ = writer.Write([]byte(`{}`))

						return
					}

					writer.Header().Set("WWW-Authenticate", `Bearer realm="`+serverURL+`/token"`)
					writer.WriteHeader(http.StatusUnauthorized)
				}
			},
		},
		{
			name: "unsupported auth challenge",
			handler: func(string) http.HandlerFunc {
				return func(writer http.ResponseWriter, _ *http.Request) {
					writer.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
					writer.WriteHeader(http.StatusUnauthorized)
				}
			},
		},
		{
			name: "cross-host auth realm rejected with credentials",
			handler: func(string) http.HandlerFunc {
				return func(writer http.ResponseWriter, _ *http.Request) {
					writer.Header().Set(
						"WWW-Authenticate",
						`Bearer realm="https://evil.example/token"`,
					)
					writer.WriteHeader(http.StatusUnauthorized)
				}
			},
		},
	}

	for _, testCase := range cases {
		t.Run(
			testCase.name,
			func(t *testing.T) {
				t.Parallel()

				var serverURL string

				server := httptest.NewServer(
					http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
						testCase.handler(serverURL)(writer, request)
					}),
				)
				defer server.Close()

				serverURL = server.URL
				client := release.NewClient(server.Client(), testActor, testToken)

				_, err := client.ResolveDigest(
					t.Context(),
					server.URL+"/agoodkind/tack-server",
					testCommitSHA,
				)
				if err == nil {
					t.Fatalf("ResolveDigest() succeeded, want error for %s", testCase.name)
				}
			},
		)
	}
}

func TestResolveDigestRejectsInvalidImageRepository(t *testing.T) {
	t.Parallel()

	client := release.NewClient(nil, "", "")

	for _, repository := range []string{
		"",
		"ghcr.io",
		"ghcr.io/",
		"ghcr.io/owner/",
		"ftp://ghcr.io/owner/app",
	} {
		_, err := client.ResolveDigest(t.Context(), repository, testCommitSHA)
		if err == nil {
			t.Fatalf("ResolveDigest(%q) succeeded, want error", repository)
		}
	}
}
