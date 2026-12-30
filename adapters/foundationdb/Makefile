LIBRARY       := 1
GO_MK_MODULES := go-build.mk

export CGO_ENABLED := 1

GO_TEST_TARGETS := -timeout 20m ./...
ifeq ($(GITHUB_ACTIONS),true)
  GO_TEST_TARGETS := -short -count=1 $(GO_TEST_TARGETS)
endif

include bootstrap.mk
