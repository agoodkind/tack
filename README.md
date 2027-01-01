# Tack

Tack is a horizontally scalable, multi-tenant project management platform: a
replacement for Plane CE, Linear, and Jira. It is not a personal tool or a
prototype.

### Everything is a node

Every entity (org, workspace, project, state, label, issue, epic, cycle, module,
comment, activity, custom type) is a node in FoundationDB with universal fields
and a property map. Relationship edges connect nodes. The system does not use
special-case entity tables. Metadata defines new entity kinds and their behavior,
never hardcoded type names.

### Build a module

Run `make help` to list module commands.

- Run `make -C server build` to compile `tack` for HTTP requests.
- Run `make -C ops build` to compile `tack-ops` for migrations and maintenance.

### Hexagonal ports and adapters

Domain models and application services depend only on port interfaces in pure Go
without importing database, broker, or transport libraries. Storage adapters
(FoundationDB, TiDB, Kafka, OpenSearch) and transport adapters (MCP,
Connect-RPC) depend inward on those ports so each technology boundary stays
isolated and replaceable.

Tack executables wire driving and driven adapters to ports in `core`:

```mermaid
flowchart TB
    subgraph Entrypoints["Executables and wiring"]
        server["server (tack)"] --> runtime["runtime"]
        ops["ops (tack-ops)"] --> runtime
        consumer["audit-consumer"]
    end

    subgraph Driving["Driving adapters"]
        mcp["adapters/mcp<br/>MCP HTTP"]
    end

    core["core<br/>Domain, services, ports<br/>Pure Go (CGO_ENABLED=0)"]

    subgraph Driven["Driven adapters"]
        fdb["adapters/foundationdb<br/>Entities and relationships"]
        tidb["adapters/tidb<br/>Auth and audit ledger"]
        kafka["adapters/kafka<br/>Audit event broker"]
        opensearch["adapters/opensearch<br/>Search index"]
    end

    runtime -->|wires| Driving
    runtime -->|wires| Driven
    ops -->|wires| Driven
    consumer -->|wires| Driven
    Driving -->|depends on| core
    Driven -->|depends on| core
```

### Design for horizontal scale

Design for many nodes even when running on one host. Avoid a single point of
write contention or a coordinator that limits additional nodes. Expansion must
require configuration and operations, not a rewrite. Do not ship designs that
require later changes to support scale.

### Accept early complexity for scale

Choose architecture for expected scale before demand increases, even when it
requires more engineering than current demand alone would justify.

### Design every operation for high request rates

Design every read, write, and background job for millions of requests per second,
including operations that currently receive little traffic. Account for
unexpected demand on any operation.

### Support unexpected use cases

Users can extend the type system. Metadata defines hierarchy as a DAG rather
than a fixed tree, and defines references, addresses, and behavior. Support
unusual requirements through the core design without a rewrite.

### Design every feature for multiple tenants

The org is the tenancy root. Include tenant isolation in identity, storage
locality, and authorization. Do not design features for a single tenant or defer
isolation until later.

## Read design and operation guides

- [Server telemetry](docs/telemetry.md) explains how Tack connects request logs, traces, metrics, and CPU profiles.
- [docs/plans/](docs/plans/) contains proposed designs, including audit subsystem
  horizontal scale and the Kafka cutover.
- [docs/runbooks/](docs/runbooks/) contains recovery and operational procedures.
- [Run search acceptance tests](docs/runbooks/search.md) provides native runner
  setup, process and cluster checks, and fixture cleanup instructions.
- Read [keys.go](adapters/foundationdb/keys.go) for FDB keys,
  [adapters/tidb/migration/migrations/](adapters/tidb/migration/migrations/) for SQL schema,
  [config.go](core/config/config.go) for configuration, and
  [docker-compose.yml](docker-compose.yml) for the stack.
