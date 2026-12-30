# This module builds Tack's generated protobuf and Connect-RPC contracts.

LIBRARY       := 1
GO_MK_MODULES := go-build.mk

include bootstrap.mk

.PHONY: generate
generate:
	buf lint && buf generate

.DEFAULT_GOAL := help
