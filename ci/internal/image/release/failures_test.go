package release_test

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"goodkind.io/tack/ci/internal/image/release"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken stdout")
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
				"ghcr.io/agoodkind/tack-ops",
				"ghcr.io/agoodkind/tack-opensearch-server",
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
				"ghcr.io/agoodkind/tack-ops",
				"ghcr.io/agoodkind/tack-opensearch-server",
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
		release.OpsImageEnv,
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
					"ghcr.io/agoodkind/tack-ops",
					"ghcr.io/agoodkind/tack-opensearch-server",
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
	pushMultiArchIndex(t, registryHost, "agoodkind/tack-ops", testCommitSHA, types.OCIImageIndex)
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
		"agoodkind/tack-opensearch-server",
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
		registryHost+"/agoodkind/tack-ops",
		registryHost+"/agoodkind/tack-opensearch-server",
	)

	if err := release.WriteDigests(failingWriter{}); err == nil {
		t.Fatal("WriteDigests() succeeded with failing stdout, want error")
	}

	if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
		t.Fatalf("GITHUB_OUTPUT created after stdout error: %v", statErr)
	}
}
