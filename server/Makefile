# BEGIN go-makefile managed header
# `make help` is the canonical source of truth for every target this repo
# supports. Run it before adding anything new. Lint, build, test, deadcode,
# release, baseline, and service-install all live in the central go-makefile
# pipeline fetched at parse time. Do NOT add project-local lint, deadcode,
# audit, fmt, vet, or staticcheck targets here. They duplicate the central
# pipeline and let agents bypass strict rules.
#
# Getting started:
#   make help                        List every target and baseline command
#   make build                       Run vet, full lint checks, and compile
#   make test                        Run tests
#   make fmt                         Apply shared formatting
#   make help-examples RULE=<rule>   Show examples for a failing lint rule
#
# Pitfalls to avoid:
#   - Do not override build, test, fmt, vet, lint, or check in this Makefile.
#   - Do not call go build or golangci-lint directly; run make build instead.
#   - Do not add a local .golangci.yml or commit a go.work file.
#   - Set BINARY, CMD, LIBRARY, and GO_MK_MODULES before include bootstrap.mk.
#   - In multi-module repos, include ../bootstrap.mk from child Makefiles and
#     run make -C <module> build and make -C <module> test for each module.
# END go-makefile managed header

BINARY        := tack
CMD           := ./cmd/server
GO_BUILD_TAGS := fdb
GO_MK_MODULES := go-build.mk

# FoundationDB Go bindings require CGO.
export CGO_ENABLED := 1

# Exclude integration tests from the server unit test target.
GO_TEST_FLAGS            := -timeout 20m
GO_TEST_EXCLUDE_PACKAGES := ./internal/test/integration

# BEGIN go-makefile managed include
# Load the shared go-makefile targets from the repository root instead of
# committing a duplicate bootstrap.mk in this module directory.
include ../bootstrap.mk
# END go-makefile managed include
