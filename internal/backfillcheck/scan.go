// Package backfillcheck fails the build when a backfill has outlived its
// removal day. It parses every non-test Go file under the working directory
// and checks each Lifetime literal: Ticket must be a string literal, RemoveBy
// must be a [time.Date] literal with a constant year, month, and day, and
// that day must not be before today. The Makefile runs it as a prerequisite
// of build (TACK-512).
package backfillcheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const lifetimeTypeName = "Lifetime"

// Run checks each backfill declaration against the current UTC date.
//
// Run writes any violations to standard error and returns the exit status.
//
//	0
func Run() int {
	return run(time.Now().UTC(), os.Stderr)
}

// run scans the working directory. It returns 0 when every backfill may stay,
// 1 when at least one must go or is not declared with literals, and 2 when a
// file cannot be read.
func run(today time.Time, out io.Writer) int {
	problems, err := scanTree(today)
	if err != nil {
		fmt.Fprintf(out, "backfillcheck: %v\n", err)

		const scanFailure = 2

		return scanFailure
	}

	for _, problem := range problems {
		fmt.Fprintln(out, problem)
	}

	if len(problems) > 0 {
		return 1
	}

	return 0
}

func scanTree(today time.Time) ([]string, error) {
	var problems []string
	err := filepath.WalkDir(
		".",
		func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if entry.IsDir() {
				if path != "." && strings.HasPrefix(entry.Name(), ".") {
					return filepath.SkipDir
				}

				return nil
			}

			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}

			found, err := checkFile(path, today)
			if err != nil {
				return err
			}

			problems = append(problems, found...)

			return nil
		},
	)
	if err != nil {
		slog.Error("backfillcheck.scan_failed", slog.String("err", err.Error()))

		return nil, fmt.Errorf("scan the working directory: %w", err)
	}

	return problems, nil
}

func checkFile(path string, today time.Time) ([]string, error) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, nil, 0)
	if err != nil {
		slog.Error(
			"backfillcheck.parse_failed",
			slog.String("path", path),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	var problems []string
	ast.Inspect(
		file,
		func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok || typeName(literal.Type) != lifetimeTypeName {
				return true
			}

			if problem := checkLifetimeLiteral(literal, today); problem != "" {
				problems = append(
					problems,
					fmt.Sprintf("%s: %s", fileSet.Position(literal.Pos()), problem),
				)
			}

			return true
		},
	)

	return problems, nil
}
