package testenv_test

import (
	"path/filepath"
	"testing"

	"goodkind.io/tack/testenv"
)

func TestRepoRootFindsComposeAboveTestenvModule(t *testing.T) {
	t.Parallel()

	want, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}

	got, err := testenv.RepoRoot(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if got != want {
		t.Fatalf("Compose directory = %q, want %q", got, want)
	}
}
