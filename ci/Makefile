# This module builds Tack's pure-Go CI image and chart tools.

LIBRARY       := 1
GO_MK_MODULES := go-build.mk

include bootstrap.mk

ifeq ($(GITHUB_ACTIONS),true)
  GO_TEST_TARGETS := -short -count=1 -timeout 10m $(GO_TEST_TARGETS)
endif
