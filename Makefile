.DEFAULT_GOAL := help

define HELP_TEXT
Choose a module with make -C <dir>.

  make -C server build           Build tack to serve HTTP requests.
  make -C ops build              Build tack-ops for migrations and maintenance.
  make -C audit-consumer build   Build audit-consumer to record audit events.
  make -C provider build         Build terraform-provider-tack for OpenTofu.
  make -C proto generate         Lint Protobuf definitions and generate Go code.

Run make -C <dir> build to check a library or CI tool.

  core                           Domain types and services
  runtime                        Server and QA runtime
  adapters/foundationdb          FoundationDB storage
  adapters/kafka                 Audit events
  adapters/mcp                   MCP tools
  adapters/opensearch            Search
  adapters/tidb                  Authentication and audit storage
  testenv                        Test services
  integration                    Cross-module integration tests
  ci                             Image and Helm tools

Run make -C <dir> help to list targets for a module.
endef
export HELP_TEXT

.PHONY: help
help:
	@printf '%s\n' "$$HELP_TEXT"

%:
	@printf '%s\n' "$$HELP_TEXT"
	@exit 1
