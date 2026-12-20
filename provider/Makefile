# This module builds terraform-provider-tack. make build and make release run
# the shared go-makefile pipeline for this module.

BINARY := terraform-provider-tack
CMD    := .
VPKG   := goodkind.io/tack/provider/internal/version

RELEASE_BINS := terraform-provider-tack:.

GO_MK_MODULES := go-build.mk go-release.mk

include bootstrap.mk

ifeq ($(GITHUB_ACTIONS),true)
  GO_TEST_TARGETS := -short -count=1 -timeout 20m $(GO_TEST_TARGETS)
endif
