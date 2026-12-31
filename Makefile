.DEFAULT_GOAL := help

define HELP_TEXT
Run make in a module directory.

  make -C server build           Build the Tack server.
  make -C ops build              Build the operator CLI.
  make -C audit-consumer build   Build the audit consumer.
  make -C provider build         Build the OpenTofu provider.
  make -C proto generate         Generate the protocol bindings.

Run make -C <dir> build to check a library or the CI tools.

  core                           Domain types and services
  runtime                        Server and QA runtime
  adapters/foundationdb          FoundationDB storage
  adapters/kafka                 Audit events
  adapters/mcp                   MCP tools
  adapters/opensearch            Search
  adapters/tidb                  Authentication and audit storage
  testenv                        Test services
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
