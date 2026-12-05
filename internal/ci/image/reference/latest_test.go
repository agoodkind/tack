package reference_test

import (
	"context"
	"errors"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"

	"goodkind.io/tack/internal/ci/image/imagetest"
)

const (
	imageOwner         = "owner"
	serverImage        = "tack-server"
	auditConsumerImage = "tack-audit-consumer"
	latestTag          = "latest"
	publishedResult    = "published=true\n"
	skippedResult      = "published=false\n"
)

func publishLatest(t *testing.T, registry, commit, mainCommit string) (string, error) {
	t.Helper()

	command := imagetest.Prepare(
		t,
		t.TempDir(),
		func(ctx context.Context) *exec.Cmd {
			return exec.CommandContext(ctx, "./ci-image", "publish-latest")
		},
	)
	command.Env = []string{
		"REGISTRY=" + registry,
		"GITHUB_REPOSITORY_OWNER=" + imageOwner,
		"GITHUB_SHA=" + commit,
		"TACK_MAIN_SHA=" + mainCommit,
	}
	output, err := command.CombinedOutput()

	return string(output), err
}

func imageTag(registry, image, tag string) string {
	return registry + "/" + imageOwner + "/" + image + ":" + tag
}

func pushPublicationIndex(t *testing.T, registry, image, commit string) v1.Hash {
	t.Helper()

	platform := v1.Platform{OS: "linux", Architecture: amd64Architecture}
	entry := mutate.IndexAddendum{Add: imagetest.Image(t, platform), Platform: &platform}

	return imagetest.PushIndex(t, imageTag(registry, image, commit), entry).Digest
}

func latestDigest(t *testing.T, registry, image string) v1.Hash {
	t.Helper()

	tag, err := name.NewTag(imageTag(registry, image, latestTag))
	if err != nil {
		t.Fatal(err)
	}

	index, err := remote.Index(tag)
	if err != nil {
		t.Fatal(err)
	}

	digest, err := index.Digest()
	if err != nil {
		t.Fatal(err)
	}

	return digest
}

func TestPublishLatest(t *testing.T) {
	registry := imagetest.StartRegistry(t)
	commit := strings.Repeat("a", 40)
	superseded := strings.Repeat("b", 40)
	serverDigest := pushPublicationIndex(t, registry, serverImage, commit)

	output, err := publishLatest(t, "unused.invalid", superseded, commit)
	if err != nil || output != skippedResult {
		t.Fatalf("superseded build: %s, %v", output, err)
	}

	output, err = publishLatest(t, registry, commit, commit)
	if err == nil || !strings.Contains(output, auditConsumerImage) {
		t.Fatalf("missing audit consumer index: %s, %v", output, err)
	}

	serverTag, err := name.NewTag(imageTag(registry, serverImage, latestTag))
	if err != nil {
		t.Fatal(err)
	}

	_, err = remote.Index(serverTag)
	registryError, ok := errors.AsType[*transport.Error](err)
	if !ok || registryError.StatusCode != http.StatusNotFound {
		t.Fatalf("server latest should be absent while audit consumer index is missing: %v", err)
	}

	auditDigest := pushPublicationIndex(t, registry, auditConsumerImage, commit)
	output, err = publishLatest(t, registry, commit, commit)
	if err != nil || output != publishedResult {
		t.Fatalf("current build: %s, %v", output, err)
	}

	if digest := latestDigest(t, registry, serverImage); digest != serverDigest {
		t.Fatalf("server latest = %s, want %s", digest, serverDigest)
	}

	if digest := latestDigest(t, registry, auditConsumerImage); digest != auditDigest {
		t.Fatalf("audit consumer latest = %s, want %s", digest, auditDigest)
	}
}
