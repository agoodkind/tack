//go:build darwin && integration

package testenv_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"goodkind.io/tack/testenv"
)

func TestMacRunnerAcceptsVerboseForms(t *testing.T) {
	for _, flags := range [][]string{{"-v"}, {"-v=true"}, {"-v", "true"}} {
		t.Run(
			strings.Join(flags, " "),
			func(t *testing.T) {
				options, _ := macFixture(t)
				options.TestArguments = append(slices.Clone(options.TestArguments), flags...)
				macPrepare(t, options)
			},
		)
	}
}

func TestMacRunnerRejectsEvidenceReuse(t *testing.T) {
	for _, existing := range []string{"directory", "broken symlink", "checkout parent"} {
		t.Run(
			existing,
			func(t *testing.T) {
				options, _ := macFixture(t)
				switch existing {
				case "directory":
					if err := os.Mkdir(options.EvidenceDirectory, 0o700); err != nil {
						t.Fatal(err)
					}
				case "broken symlink":
					if err := os.Symlink(
						filepath.Join(t.TempDir(), "missing"),
						options.EvidenceDirectory,
					); err != nil {
						t.Fatal(err)
					}
				case "checkout parent":
					options.EvidenceDirectory = filepath.Dir(options.Root)
				}
				if _, err := testenv.RunMacTests(t.Context(), options); err == nil ||
					strings.Contains(err.Error(), "inspect required immutable local image") {
					t.Fatalf("RunMacTests accepted existing evidence: %v", err)
				}
			},
		)
	}
}

func TestMacRunnerRejectsCheckoutAndImage(t *testing.T) {
	for _, invalid := range []string{
		"module",
		"nested root",
		"integration",
		"image",
		"canceled",
		"deadline",
	} {
		t.Run(
			invalid,
			func(t *testing.T) {
				options, _ := macFixture(t)
				ctx := t.Context()
				expectedCode := 1
				switch invalid {
				case "module":
					macWrite(t, options.Root, "server/go.mod", "module example.com/other\n")
				case "nested root":
					options.Root = filepath.Join(options.Root, "internal")
				case "integration":
					if err := os.Remove(
						filepath.Join(
							options.Root,
							"server/internal/test/integration/example_test.go",
						),
					); err != nil {
						t.Fatal(err)
					}
				case "image":
					options.Image = "latest"
				case "canceled":
					canceled, cancel := context.WithCancel(ctx)
					cancel()
					ctx = canceled
					expectedCode = 130
				case "deadline":
					deadline, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
					defer cancel()
					ctx = deadline
				}
				if result, err := testenv.RunMacTests(ctx, options); err == nil || strings.Contains(
					err.Error(),
					"inspect required immutable local image",
				) ||
					result.ExitCode != expectedCode {
					t.Fatalf("RunMacTests invalid %s: result=%+v error=%v", invalid, result, err)
				}
			},
		)
	}
}

func TestMacRunnerResolvesSymlinks(t *testing.T) {
	options, _ := macFixture(t)
	root := options.Root
	alias := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	parentAlias := filepath.Join(t.TempDir(), "evidence-parent")
	if err := os.Symlink(parent, parentAlias); err != nil {
		t.Fatal(err)
	}
	options.Root = alias
	options.EvidenceDirectory = filepath.Join(parentAlias, "evidence")
	invocation := macPrepare(t, options)
	if invocation.Root != root || invocation.Service.WorkingDir != root {
		t.Fatalf("runner did not resolve checkout root: %+v", invocation)
	}
	if _, err := os.Stat(filepath.Join(parent, "evidence/source.sha256")); err != nil {
		t.Fatalf("runner did not resolve evidence parent: %v", err)
	}
}
