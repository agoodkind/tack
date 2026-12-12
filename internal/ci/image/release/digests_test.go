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

	outputPath := filepath.Join(t.TempDir(), "github-output")
	setDigestEnv(
		t,
		testCommitSHA,
		outputPath,
		registryHost+"/agoodkind/tack-server",
		registryHost+"/agoodkind/tack-audit-consumer",
	)

	if err := release.WriteDigests(failingWriter{}); err == nil {
		t.Fatal("WriteDigests() succeeded with failing stdout, want error")
	}

	if _, statErr := os.Stat(outputPath); !os.IsNotExist(statErr) {
		t.Fatalf("GITHUB_OUTPUT created after stdout error: %v", statErr)
	}
}
