package testenv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"
)

const composeFileName = "docker-compose.yml"

var errComposeMissing = errors.New("cannot find docker-compose.yml in this directory or above")

// composeFile is the part of the stack file the test engines read.
type composeFile struct {
	Services map[string]composeService `yaml:"services"`
}

// composeService is one service of the stack file.
type composeService struct {
	Image string `yaml:"image"`
}

// defaultedVariable matches the compose form ${NAME:-default}.
var defaultedVariable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*):-([^}]*)\}`)

// serviceImage returns the image the stack file runs for service, with any
// ${NAME:-default} reference resolved the way compose resolves it.
func serviceImage(ctx context.Context, service string) (string, error) {
	root, err := repoRoot(ctx)
	if err != nil {
		return "", err
	}

	path := filepath.Join(root, composeFileName)
	contents, err := os.ReadFile(path)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.compose.read_failed", slog.String("err", err.Error()))
		return "", fmt.Errorf("read %s: %w", path, err)
	}

	var stack composeFile
	if err := yaml.Unmarshal(contents, &stack); err != nil {
		slog.ErrorContext(ctx, "testenv.compose.parse_failed", slog.String("err", err.Error()))
		return "", fmt.Errorf("parse %s: %w", path, err)
	}

	image := stack.Services[service].Image
	if image == "" {
		return "", fmt.Errorf("%s declares no image for service %s", path, service)
	}

	return defaultedVariable.ReplaceAllStringFunc(
		image,
		func(reference string) string {
			parts := defaultedVariable.FindStringSubmatch(reference)
			if value := os.Getenv(parts[1]); value != "" {
				return value
			}

			return parts[2]
		},
	), nil
}

// repoRoot finds the Compose file even when a nested module starts the test.
func repoRoot(ctx context.Context) (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		slog.ErrorContext(ctx, "testenv.workdir_failed", slog.String("err", err.Error()))
		return "", fmt.Errorf("read the working directory: %w", err)
	}

	for {
		if _, statErr := os.Stat(filepath.Join(directory, composeFileName)); statErr == nil {
			return directory, nil
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("locate %s in %s: %w", composeFileName, directory, statErr)
		}

		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errComposeMissing
		}

		directory = parent
	}
}

// randomHex returns size random bytes, hex encoded.
func randomHex(ctx context.Context, size int) (string, error) {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		slog.ErrorContext(ctx, "testenv.random_failed", slog.String("err", err.Error()))
		return "", fmt.Errorf("read random bytes: %w", err)
	}

	return hex.EncodeToString(buffer), nil
}
