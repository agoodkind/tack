package core_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCoreImportBoundaries(t *testing.T) {
	t.Parallel()

	forbiddenCorePrefixes := []string{
		"goodkind.io/tack/internal/adapters",
		"goodkind.io/tack/internal/audit",
		"goodkind.io/tack/internal/auditconsumer",
		"goodkind.io/tack/internal/auditrelay",
		"goodkind.io/tack/internal/ops",
		"goodkind.io/tack/internal/runtime",
		"goodkind.io/tack/internal/servercli",
		"goodkind.io/tack/internal/testenv",
		"github.com/apple/foundationdb/bindings/go",
		"database/sql",
		"github.com/go-sql-driver/mysql",
		"github.com/pressly/goose/v3",
		"github.com/twmb/franz-go",
		"github.com/opensearch-project/opensearch-go",
		"github.com/mark3labs/mcp-go",
		"github.com/moby/moby",
		"github.com/aws/aws-sdk-go-v2",
	}

	assertNoForbiddenImports(t, ".", forbiddenCorePrefixes)
}

func TestNonFoundationDBAdaptersDoNotImportFoundationDB(t *testing.T) {
	t.Parallel()

	adaptersRoot := filepath.Join("..", "internal", "adapters")
	entries, err := filepath.Glob(filepath.Join(adaptersRoot, "*"))
	if err != nil {
		t.Fatalf("list adapter directories: %v", err)
	}

	for _, entry := range entries {
		if filepath.Base(entry) == "foundationdb" {
			continue
		}

		assertNoForbiddenImports(
			t,
			entry,
			[]string{"github.com/apple/foundationdb/bindings/go"},
		)
	}
}

func assertNoForbiddenImports(t *testing.T, root string, forbiddenPrefixes []string) {
	t.Helper()

	fset := token.NewFileSet()
	walkErr := filepath.WalkDir(
		root,
		func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}

			file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Errorf("parse imports in %s: %v", path, parseErr)

				return nil
			}

			for _, imp := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(imp.Path.Value)
				if unquoteErr != nil {
					t.Errorf("unquote import %s in %s: %v", imp.Path.Value, path, unquoteErr)

					continue
				}

				for _, prefix := range forbiddenPrefixes {
					if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
						t.Errorf("%s imports forbidden package %q", path, importPath)
					}
				}
			}

			return nil
		},
	)
	if walkErr != nil {
		t.Fatalf("walk %s: %v", root, walkErr)
	}
}
