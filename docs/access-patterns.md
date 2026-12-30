# Tack data access patterns

Tack separates product state, authentication and compliance records, and ranked search across three stores so each store handles the workload it fits best.

## Store boundaries

Each store owns a distinct class of data and never duplicates another store's authoritative records.

| Store | Authoritative data | Request path role |
| --- | --- | --- |
| FoundationDB | Nodes, materialized views, global resolve records, secondary property indexes, references, relationships, sequences, search work queues, and delete jobs | Primary read and write store for all product operations |
| TiDB | Users, API tokens, organization memberships, and the compliance audit ledger | Authentication, authorization checks, and permanent audit storage |
| OpenSearch | Physical search indexes and point-in-time ranked snapshots | Ranked candidate retrieval for `tack_search` |

[keys.go](../internal/adapters/foundationdb/keys.go) defines every FoundationDB key family and tuple layout. Every product key places the organization ID early in the tuple for tenant locality, except global lookup keys (`node_resolve`) and cross-tenant background queues (`ops_outbox`, `node_delete_job`, and audit read recovery).

## Product read patterns

Every service and tool read uses `NodeReader`, which reads materialized `node_view` records rather than primary `node_instance` records. Callers address entities by UUID or human-readable reference without passing an organization ID; the reader resolves the organization and type through `node_resolve` first.

| Operation | Key families read | Transaction shape |
| --- | --- | --- |
| Single node lookup | `node_resolve`, then `node_view` | One read transaction |
| Batched view lookup | `node_resolve` for all IDs in parallel, then `node_view` in parallel | One bounded read transaction per batch |
| Paged list by type | `node_view` range under `(orgID, nodeType)` | Bounded page transactions advancing by last key |
| Paged list by indexed property | `node_by_property` range, then `node_view` per match | Bounded page transactions advancing by last key |
| Relationship lookup | `relationship` (by source) or `relationship_reverse` then `relationship` (by target) | Bounded page transactions; target lookups batch forward reads in parallel |
| Ranked search (`tack_search`) | OpenSearch point-in-time batch, then FoundationDB visited checks, summary authorization, and view reads | One OpenSearch query per batch plus bounded FoundationDB read transactions |

During `tack_search`, OpenSearch returns candidate node IDs only. Tack always re-reads current FoundationDB views and ancestry to enforce live organization and hierarchy access before returning a page, so stale search index entries cannot leak deleted or restricted nodes.

## Product write and delete patterns

Create and update paths write the primary `node_instance` record, materialized `node_view` record, `node_resolve` record, secondary `node_by_property` indexes, reference ownership keys, relationships, write-fence bump, and search work markers inside one atomic FoundationDB transaction.

Before mutating or deleting a node, Tack reads a bounded mutation snapshot in one transaction. Both incoming and outgoing edge reads stop at the single-transaction edge limit. When outgoing edges exceed that limit, the snapshot still loads outgoing `child_of` edges so parent updates remain accurate.

Deletes follow two paths based on fan-out and hierarchy children:

- A leaf node within the single-transaction edge limit deletes atomically in one transaction.
- A container with children or a node exceeding the incoming or outgoing edge limit creates a durable `node_delete_job` record. Each job step runs one bounded FoundationDB transaction that clears one page of edges, moves eligible direct children, or deletes one leaf. A request runs steps up to its time budget, and the background delete resumer finishes any remaining steps.

## Caching boundaries

Tack runs multiple application replicas on K3s. In-process caching applies only to identity and membership data with explicit invalidation or short lifetimes.

| Data | Cached in process? | Invalidation and consistency |
| --- | --- | --- |
| API token hashes, user records, and organization memberships | Yes | Short TTL per process; local membership writes invalidate the local entry immediately, and other replicas converge within the TTL |
| Reference labels and assignees within one render | Request-scoped only | Discarded when the request finishes; never shared across requests |
| Materialized `node_view` records | No | Read directly from FoundationDB on every request so edits on one replica appear immediately on every other replica |

Product views do not use a cross-request in-memory cache because single-key and batched FoundationDB reads are fast, while the actual latency risks come from unbatched sequential transactions and unbounded range scans.
