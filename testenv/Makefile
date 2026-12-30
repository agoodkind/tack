# This module builds Tack's test environment fixtures.

LIBRARY       := 1
GO_MK_MODULES := go-build.mk

ifeq ($(GITHUB_ACTIONS),true)
  GO_TEST_TARGETS := -short -count=1 ./...
endif

include bootstrap.mk
