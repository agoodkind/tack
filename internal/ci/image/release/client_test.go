package release_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"goodkind.io/tack/internal/ci/image/release"
)

const (
	testCommitSHA       = "0123456789abcdef0123456789abcdef01234567"
	ociIndexMediaType   = "application/vnd.oci.image.index.v1+json"
	dockerListMediaType = "application/vnd.docker.distribution.manifest.list.v2+json"
	testActor           = "octocat"
	testToken           = "ghs_test_secret"
)

func testDigest(repeat string) string {
	return "sha256:" + strings.Repeat(repeat, 32)
}

func TestResolveDigestBearerTokenExchange(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		tokenField  string
		realmQuery  string
		contentType string
		digest      string
	}{
		{
			name:        "OCI image index with token field",
			tokenField:  "token",
			realmQuery:  "",
			contentType: ociIndexMediaType,
			digest:      testDigest("a1"),
		},
		{
			name:        "Docker manifest list with access_token and realm query",
			tokenField:  "access_token",
			realmQuery:  "?account=ci",
			contentType: dockerListMediaType + "; charset=utf-8",
			digest:      testDigest("b2"),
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
						switch request.URL.Path {
						case "/token":
							user, pass, ok := request.BasicAuth()
							if !ok || user != testActor || pass != testToken {
								t.Errorf(
									"BasicAuth = (%q, %q, %v), want (%q, %q, true)",
									user,
									pass,
									ok,
									testActor,
									testToken,
								)
							}

							if request.URL.Query().Get("service") != "test-registry" {
								t.Errorf(
									"service = %q, want test-registry",
									request.URL.Query().Get("service"),
								)
							}

							if request.URL.Query().Get(
								"scope",
							) != "repository:agoodkind/tack-server:pull" {
								t.Errorf("scope = %q", request.URL.Query().Get("scope"))
							}

							if testCase.realmQuery != "" && request.URL.Query().Get(
								"account",
							) != "ci" {
								t.Errorf(
									"account = %q, want ci",
									request.URL.Query().Get("account"),
								)
							}

							writer.Header().Set("Content-Type", "application/json")
							_ = json.NewEncoder(writer).Encode(map[string]string{
								testCase.tokenField: "registry-jwt",
							})

						case "/v2/agoodkind/tack-server/manifests/" + testCommitSHA:
							if request.Method != http.MethodHead {
								t.Errorf("method = %s, want HEAD", request.Method)
							}

							accept := request.Header.Get("Accept")
							if !strings.Contains(accept, ociIndexMediaType) ||
								!strings.Contains(accept, dockerListMediaType) {
								t.Errorf("Accept = %q, missing manifest list media types", accept)
							}

							if request.Header.Get("Authorization") != "Bearer registry-jwt" {
								writer.Header().Set(
									"WWW-Authenticate",
									`Bearer realm="`+serverURL+`/token`+testCase.realmQuery+
										`",service="test-registry",scope="repository:agoodkind/tack-server:pull"`,
								)
								writer.WriteHeader(http.StatusUnauthorized)

								return
							}

							writer.Header().Set("Content-Type", testCase.contentType)
							writer.Header().Set("Docker-Content-Digest", testCase.digest)
							writer.WriteHeader(http.StatusOK)

						default:
							http.NotFound(writer, request)
						}
					}),
				)
				defer server.Close()

				serverURL = server.URL
				client := release.NewClient(server.Client(), testActor, testToken)

				got, err := client.ResolveDigest(
					t.Context(),
					server.URL+"/agoodkind/tack-server",
					testCommitSHA,
				)
				if err != nil {
					t.Fatalf("ResolveDigest() error = %v", err)
				}

				if got != testCase.digest {
					t.Fatalf("ResolveDigest() = %q, want %q", got, testCase.digest)
				}
			},
		)
	}
}

func TestResolveDigestDirectSuccess(t *testing.T) {
	t.Parallel()

	want := testDigest("c3")
	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path != "/v2/agoodkind/tack-server/manifests/"+testCommitSHA {
				http.NotFound(writer, request)

				return
			}

			writer.Header().Set("Content-Type", ociIndexMediaType)
			writer.Header().Set("Docker-Content-Digest", want)
			writer.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	client := release.NewClient(server.Client(), "", "")

	got, err := client.ResolveDigest(
		t.Context(),
		server.URL+"/agoodkind/tack-server",
		testCommitSHA,
	)
	if err != nil {
		t.Fatalf("ResolveDigest() error = %v", err)
	}

	if got != want {
		t.Fatalf("ResolveDigest() = %q, want %q", got, want)
	}
}
