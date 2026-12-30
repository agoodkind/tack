package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"goodkind.io/gklog"
	"goodkind.io/tack/core/version"
)

func ensureDir(path string) error {
	if path == "" {
		return nil
	}

	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		slog.Error("log.directory.create_failed", slog.String("err", err.Error()))

		return fmt.Errorf("create log directory %s: %w", dir, err)
	}

	return nil
}

func parseLogLevel(level string) slog.Level {
	levels := map[string]slog.Level{
		"info":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"warning": slog.LevelWarn,
		"error":   slog.LevelError,
	}
	if parsed, found := levels[strings.ToLower(strings.TrimSpace(level))]; found {
		return parsed
	}

	return slog.LevelDebug
}

func buildVersion() string {
	commit := version.Commit()
	if commit != "dev" && len(commit) > 12 {
		commit = commit[:12]
	}

	if version.Dirty() {
		commit += "+dirty"
	}

	if buildTime := version.BuildTime(); buildTime != "unknown" {
		return fmt.Sprintf("%s built %s", commit, buildTime)
	}

	return commit
}

// WithLogger stores a logger carrying pre-attached fields into the context.
//
// Mirrors gklog.WithLogger so existing callers in this codebase keep working
// unchanged.
//
//	{"request_id":"req1"}
func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return gklog.WithLogger(ctx, l)
}

// L returns the logger stored in ctx, falling back to [slog.Default].
//
// Wraps gklog.L so call sites in tack do not need to import gklog directly.
//
//	{"request_id":"req1"}
func L(ctx context.Context) *slog.Logger {
	return gklog.L(ctx)
}
