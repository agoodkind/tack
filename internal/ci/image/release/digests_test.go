package release_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"goodkind.io/tack/internal/ci/image/release"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken stdout")
}

func setDigestEnv(
	t *testing.T,
	commitSHA string,
	outputPath string,
	serverImage string,
	consumerImage string,
) {
	t.Helper()
	t.Setenv(release.GitHubSHAEnv, commitSHA)
	t.Setenv(release.GitHubOutputEnv, outputPath)
	t.Setenv(release.GitHubActorEnv, testActor)
	t.Setenv(release.GitHubAuthEnv, testToken)
	t.Setenv(release.ServerImageEnv, serverImage)
	t.Setenv(release.AuditConsumerImageEnv, consumerImage)
}

func TestIsCommitSHA(t *testing.T) {
	t.Parallel()

	cases := []struct {
		value string
		want  bool
	}{
		{testCommitSHA, true},
		{"0123456", false},
		{"0123456789ABCDEF0123456789ABCDEF01234567", false},
		{"0123456789abcdef0123456789abcdef0123456g", false},
		{"", false},
	}

	for _, testCase := range cases {
		if got := release.IsCommitSHA(testCase.value); got != testCase.want {
			t.Errorf("IsCommitSHA(%q) = %v, want %v", testCase.value, got, testCase.want)
		}
	}
}

func TestWriteDigestsAppendsGitHubOutput(t *testing.T) {
	serverDigest := testDigest("1a")
	consumerDigest := testDigest("2b")

	var serverURL string

	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.URL.Path == "/token" {
				writer.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(writer).Encode(map[string]string{"token": "jwt-token"})

				return
			}

			if request.Header.Get("Authorization") != "Bearer jwt-token" {
				writer.Header().
					Set(
						"WWW-Authenticate",
						`Bearer realm="`+serverURL+`/token",service="ghcr.io"`,
					)
				writer.WriteHeader(http.StatusUnauthorized)

				return
			}

			switch request.URL.Path {
			case "/v2/agoodkind/tack-server/manifests/" + testCommitSHA:
				writer.Header().Set("Content-Type", ociIndexMediaType)
				writer.Header().Set("Docker-Content-Digest", serverDigest)
				writer.WriteHeader(http.StatusOK)
			case "/v2/agoodkind/tack-audit-consumer/manifests/" + testCommitSHA:
				writer.Header().Set("Content-Type", dockerListMediaType)
				writer.Header().Set("Docker-Content-Digest", consumerDigest)
				writer.WriteHeader(http.StatusOK)
			default:
				http.NotFound(writer, request)
			}
		}),
	)
	defer server.Close()

	serverURL = server.URL

	outputPath := filepath.Join(t.TempDir(), "github-output")
	if err := os.WriteFile(outputPath, []byte("prior=value\n"), 0o600); err != nil {
		t.Fatalf("seed GITHUB_OUTPUT: %v", err)
	}

	setDigestEnv(
		t,
		testCommitSHA,
		outputPath,
		server.URL+"/agoodkind/tack-server",
		server.URL+"/agoodkind/tack-audit-consumer",
	)

	var stdout bytes.Buffer

	if err := release.WriteDigests(&stdout); err != nil {
		t.Fatalf("WriteDigests() error = %v", err)
	}

	wantLines := "server_digest=" + serverDigest + "\nconsumer_digest=" + consumerDigest + "\n"
	if stdout.String() != wantLines {
		t.Fatalf("stdout = %q, want %q", stdout.String(), wantLines)
	}

	raw, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}

	wantFile := "prior=value\n" + wantLines
	if string(raw) != wantFile {
		t.Fatalf("GITHUB_OUTPUT = %q, want %q", string(raw), wantFile)
	}
}

func TestWriteDigestsRejectsInvalidSHA(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "github-output")
	setDigestEnv(
		t,
		"not-a-sha",
		outputPath,
		"ghcr.io/agoodkind/tack-server",
		"ghcr.io/agoodkind/tack-audit-consumer",
	)

	var stdout bytes.Buffer

	if err := release.WriteDigests(&stdout); err == nil {
		t.Fatal("WriteDigests() succeeded with invalid GITHUB_SHA, want error")
	}

	if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
		t.Fatalf("GITHUB_OUTPUT created on invalid SHA: %v", statErr)
	}
}

func TestWriteDigestsRejectsMissingEnvironmentVariable(t *testing.T) {
	keys := []string{
		release.GitHubSHAEnv,
		release.GitHubOutputEnv,
		release.GitHubActorEnv,
		release.GitHubAuthEnv,
		release.ServerImageEnv,
		release.AuditConsumerImageEnv,
	}

	for _, missing := range keys {
		t.Run(
			"missing "+missing,
			func(t *testing.T) {
				setDigestEnv(
					t,
					testCommitSHA,
					filepath.Join(t.TempDir(), "github-output"),
					"ghcr.io/agoodkind/tack-server",
					"ghcr.io/agoodkind/tack-audit-consumer",
				)

				if err := os.Unsetenv(missing); err != nil {
					t.Fatalf("unset %s: %v", missing, err)
				}

				var stdout bytes.Buffer

				if err := release.WriteDigests(&stdout); err == nil {
					t.Fatalf("WriteDigests() succeeded without %s, want error", missing)
				}
			},
		)
	}
}

func TestWriteDigestsStdoutFailureSkipsOutputFile(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", ociIndexMediaType)
			writer.Header().Set("Docker-Content-Digest", testDigest("3c"))
			writer.WriteHeader(http.StatusOK)
		}),
	)
	defer server.Close()

	outputPath := filepath.Join(t.TempDir(), "github-output")
	setDigestEnv(
		t,
		testCommitSHA,
		outputPath,
		server.URL+"/agoodkind/tack-server",
		server.URL+"/agoodkind/tack-audit-consumer",
	)

	if err := release.WriteDigests(failingWriter{}); err == nil {
		t.Fatal("WriteDigests() succeeded with failing stdout, want error")
	}

	if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
		t.Fatalf("GITHUB_OUTPUT created after stdout error: %v", statErr)
	}
}
