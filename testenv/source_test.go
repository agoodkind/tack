//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/client"
	"golang.org/x/mod/modfile"

	"goodkind.io/tack/testenv"
)

func macOwnershipFixture(
	t *testing.T,
	mode string,
) (testenv.MacTestOptions, *client.Client, string) {
	t.Helper()
	options, docker, project := macDockerFixture(t)
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	integrationModule, err := os.ReadFile(filepath.Join(root, "integration/go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	module, err := modfile.Parse("integration/go.mod", integrationModule, nil)
	if err != nil {
		t.Fatal(err)
	}
	macWrite(t, options.Root, "integration/go.mod", string(integrationModule))
	files := []string{"integration/go.sum"}
	for _, replacement := range module.Replace {
		if replacement.New.Version == "" {
			files = append(files, filepath.Join("integration", replacement.New.Path, "go.mod"))
		}
	}
	for _, relative := range files {
		contents, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatal(err)
		}
		macWrite(t, options.Root, relative, string(contents))
	}
	for _, directory := range []string{"testenv", "core", "adapters/opensearch"} {
		err = filepath.WalkDir(
			filepath.Join(root, directory),
			func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() {
					if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "dist" ||
						entry.Name() == "test" || entry.Name() == "testdata" {
						return filepath.SkipDir
					}
					return nil
				}
				if strings.HasSuffix(path, "_test.go") {
					return nil
				}
				relative, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				contents, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				macWrite(t, options.Root, relative, string(contents))
				return nil
			},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	for source, target := range map[string]string{
		"testdata/macrunnerfixture/ownership.go":      "testenv/mac_runner_ownership_fixture.go",
		"testdata/macrunnerfixture/ownership_disk.go": "testenv/mac_runner_disk_fixture.go",
		"testdata/macrunnerfixture/ownership_test.go": "integration/example_test.go",
	} {
		contents, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		macWrite(t, options.Root, target, string(contents))
	}
	options.TestArguments = []string{
		"-run=^TestMacOwnership" + mode + "$",
		"-count=1",
		"-timeout=10m",
		"-tags=macrunnerfixture,runtimeaudit",
	}
	return options, docker, project
}
