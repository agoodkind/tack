package release_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"goodkind.io/tack/internal/ci/image/release"
)

const testSourceRepository = "agoodkind/tack"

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
	openSearchImage string,
) {
	t.Helper()
	t.Setenv(release.GitHubRepositoryEnv, testSourceRepository)
	t.Setenv(release.GitHubSHAEnv, commitSHA)
	t.Setenv(release.GitHubOutputEnv, outputPath)
	t.Setenv(release.GitHubActorEnv, testActor)
	t.Setenv(release.GitHubAuthEnv, testToken)
	t.Setenv(release.ServerImageEnv, serverImage)
	t.Setenv(release.AuditConsumerImageEnv, consumerImage)
	t.Setenv(release.OpenSearchImageEnv, openSearchImage)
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
	server := httptest.NewServer(registry.New())
	defer server.Close()

	registryHost := server.Listener.Addr().String()
	serverDigest := pushMultiArchIndex(
		t,
		registryHost,
		"agoodkind/tack-server",
		testCommitSHA,
		types.OCIImageIndex,
	)
	consumerDigest := pushMultiArchIndex(
		t,
		registryHost,
		"agoodkind/tack-audit-consumer",
		testCommitSHA,
		types.DockerManifestList,
	)
	openSearchDigest := pushMultiArchIndex(
		t,
		registryHost,
		"agoodkind/tack-opensearch",
		testCommitSHA,
		types.OCIImageIndex,
	)

	outputPath := filepath.Join(t.TempDir(), "github-output")
	if err := os.WriteFile(outputPath, []byte("prior=value\n"), 0o600); err != nil {
		t.Fatalf("seed GITHUB_OUTPUT: %v", err)
	}

	setDigestEnv(
		t,
		testCommitSHA,
		outputPath,
		registryHost+"/agoodkind/tack-server",
		registryHost+"/agoodkind/tack-audit-consumer",
		registryHost+"/agoodkind/tack-opensearch",
	)

	var stdout bytes.Buffer

	if err := release.WriteDigests(&stdout); err != nil {
		t.Fatalf("WriteDigests() error = %v", err)
	}

	raw, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}

	wantFile := "prior=value\n" + stdout.String()
	if string(raw) != wantFile {
		t.Fatalf("GITHUB_OUTPUT = %q, want %q", string(raw), wantFile)
	}

	outputs := parseOutputLines(t, stdout.String())
	if outputs["server_digest"] != serverDigest {
		t.Fatalf("server_digest = %q, want %q", outputs["server_digest"], serverDigest)
	}

	if outputs["consumer_digest"] != consumerDigest {
		t.Fatalf("consumer_digest = %q, want %q", outputs["consumer_digest"], consumerDigest)
	}

	if outputs["opensearch_digest"] != openSearchDigest {
		t.Fatalf("opensearch_digest = %q, want %q", outputs["opensearch_digest"], openSearchDigest)
	}

	var dispatchInputs map[string]string
	if err := json.Unmarshal([]byte(outputs["dispatch_inputs"]), &dispatchInputs); err != nil {
		t.Fatalf("unmarshal dispatch_inputs: %v", err)
	}

	if dispatchInputs["source_repository"] != testSourceRepository {
		t.Fatalf(
			"source_repository = %q, want %q",
			dispatchInputs["source_repository"],
			testSourceRepository,
		)
	}

	if dispatchInputs["commit"] != testCommitSHA {
		t.Fatalf("commit = %q, want %q", dispatchInputs["commit"], testCommitSHA)
	}

	var digests map[string]string
	if err := json.Unmarshal([]byte(dispatchInputs["digests"]), &digests); err != nil {
		t.Fatalf("unmarshal digests: %v", err)
	}

	if digests["server_digest"] != serverDigest ||
		digests["consumer_digest"] != consumerDigest ||
		digests["opensearch_digest"] != openSearchDigest {
		t.Fatalf(
			"digests = %v, want server=%q consumer=%q opensearch=%q",
			digests,
			serverDigest,
			consumerDigest,
			openSearchDigest,
		)
	}
}

func parseOutputLines(t *testing.T, content string) map[string]string {
	t.Helper()

	values := make(map[string]string)

	for _, line := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			t.Fatalf("malformed output line %q", line)
		}

		values[key] = value
	}

	return values
}

func TestWriteDigestsRejectsInvalidInputs(t *testing.T) {
	t.Run(
		"invalid GITHUB_SHA",
		func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "github-output")
			setDigestEnv(
				t,
				"not-a-sha",
				outputPath,
				"ghcr.io/agoodkind/tack-server",
				"ghcr.io/agoodkind/tack-audit-consumer",
				"ghcr.io/agoodkind/tack-opensearch",
			)

			var stdout bytes.Buffer

			if err := release.WriteDigests(&stdout); err == nil {
				t.Fatal("WriteDigests() succeeded with invalid GITHUB_SHA, want error")
			}

			if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
				t.Fatalf("GITHUB_OUTPUT created on invalid SHA: %v", statErr)
			}
		},
	)

	t.Run(
		"invalid GITHUB_REPOSITORY",
		func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "github-output")
			setDigestEnv(
				t,
				testCommitSHA,
				outputPath,
				"ghcr.io/agoodkind/tack-server",
				"ghcr.io/agoodkind/tack-audit-consumer",
				"ghcr.io/agoodkind/tack-opensearch",
			)
			t.Setenv(release.GitHubRepositoryEnv, "not-a-repo")

			var stdout bytes.Buffer

			if err := release.WriteDigests(&stdout); err == nil {
				t.Fatal("WriteDigests() succeeded with invalid GITHUB_REPOSITORY, want error")
			}
		},
	)
}

func TestWriteDigestsRejectsMissingEnvironmentVariable(t *testing.T) {
	keys := []string{
		release.GitHubRepositoryEnv,
		release.GitHubSHAEnv,
		release.GitHubOutputEnv,
		release.GitHubActorEnv,
		release.GitHubAuthEnv,
		release.ServerImageEnv,
		release.AuditConsumerImageEnv,
		release.OpenSearchImageEnv,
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
					"ghcr.io/agoodkind/tack-opensearch",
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
	server := httptest.NewServer(registry.New())
	defer server.Close()

	registryHost := server.Listener.Addr().String()
	pushMultiArchIndex(t, registryHost, "agoodkind/tack-server", testCommitSHA, types.OCIImageIndex)
	pushMultiArchIndex(
		t,
		registryHost,
		"agoodkind/tack-audit-consumer",
		testCommitSHA,
		types.OCIImageIndex,
	)
	pushMultiArchIndex(
		t,
		registryHost,
		"agoodkind/tack-opensearch",
		testCommitSHA,
		types.OCIImageIndex,
	)

	outputPath := filepath.Join(t.TempDir(), "github-output")
	setDigestEnv(
		t,
		testCommitSHA,
		outputPath,
		registryHost+"/agoodkind/tack-server",
		registryHost+"/agoodkind/tack-audit-consumer",
		registryHost+"/agoodkind/tack-opensearch",
	)

	if err := release.WriteDigests(failingWriter{}); err == nil {
		t.Fatal("WriteDigests() succeeded with failing stdout, want error")
	}

	if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
		t.Fatalf("GITHUB_OUTPUT created after stdout error: %v", statErr)
	}
}
