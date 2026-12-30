// Package version exposes build metadata injected at compile time via
// ldflags and a self-computed binary hash at startup.
package version

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"sync"
)

// Set at compile time via -ldflags:
//
//	-X goodkind.io/tack/internal/version.commit=$(COMMIT)
//	-X goodkind.io/tack/internal/version.buildTime=$(BUILD_TIME)
//	-X goodkind.io/tack/internal/version.tag=$(VERSION)
//	-X goodkind.io/tack/internal/version.dirty=$(DIRTY)
const unknown = "unknown"

var (
	commit    string
	buildTime string
	tag       string
	dirty     string
)

var (
	buildHash     string
	buildHashOnce sync.Once
)

// Commit returns the revision identifier.
//
// An unstamped build uses the development label.
//
//	"dev"
func Commit() string { return def(commit, "dev") }

// BuildTime returns the build timestamp.
//
// An unstamped build lacks a timestamp.
//
//	unknown
func BuildTime() string { return def(buildTime, unknown) }

// Tag returns the version label.
//
// An unstamped build uses the development label.
//
//	"dev"
func Tag() string { return def(tag, "dev") }

// Dirty reports whether the build marked the source tree dirty.
//
// An unstamped build reports a clean tree.
//
//	false
func Dirty() bool { return dirty == "true" }

// BuildHash returns the first 12 hex chars of the SHA-256 of the running
// binary.
//
// Computed once on first call.
//
//	unknown
func BuildHash() string {
	buildHashOnce.Do(func() {
		buildHash = computeBuildHash()
	})

	return buildHash
}

func computeBuildHash() string {
	exe, err := os.Executable()
	if err != nil {
		return unknown
	}

	file, err := os.Open(exe)
	if err != nil {
		return unknown
	}

	defer func() { _ = file.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return unknown
	}

	return hex.EncodeToString(h.Sum(nil))[:12]
}

func def(val, fallback string) string {
	if val == "" {
		return fallback
	}

	return val
}
