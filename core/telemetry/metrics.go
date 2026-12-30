package telemetry

import (
	"expvar"
)

// Process-global counters. Exposed at /debug/vars so an external watcher can
// scrape them. expvar is the lightest-weight option; we reach for Prometheus
// when we deploy a second instance and need labelled aggregation.
//
// Naming convention follows the rest of the codebase: dot-separated, lower
// snake. tack_ prefix reserves the namespace inside the global expvar map so
// counters from other packages cannot collide.
var (
	// FDB transaction lifecycle.
	fdbTxTotal    = expvar.NewInt("tack_fdb_tx_total")
	fdbTxErrTotal = expvar.NewInt("tack_fdb_tx_err_total")

	// MCP tool lifecycle. Map keys are tool names (e.g. tack_create_issue).
	mcpToolCalls  = expvar.NewMap("tack_mcp_tool_calls")
	mcpToolErrors = expvar.NewMap("tack_mcp_tool_errors")

	// Resolver miss counters per scope level. Keys are level names like
	// "scope" and "node_id".
	resolverMisses = expvar.NewMap("tack_resolver_miss_total")

	// Audit ledger lifecycle. Keys on records and dropped maps are verbs; the
	// dropped map's secondary dimension (stage) is folded into the key as
	// "verb:stage" so a single [expvar.Map] suffices.
	auditRecords = expvar.NewMap("tack_audit_records_total")
	auditDropped = expvar.NewMap("tack_audit_dropped_total")
	auditSpilled = expvar.NewMap("tack_audit_spilled_total")
)

// IncFDBTx records one successful FDB transaction.
//
// A first success changes the total from zero to one.
//
//	tack_fdb_tx_total: 1
func IncFDBTx() { fdbTxTotal.Add(1) }

// IncFDBTxErr records one failed FDB transaction.
//
// IncFDBTx is not also called in the error path, so callers want to mirror
// this in the same place.
//
//	tack_fdb_tx_err_total: 1
func IncFDBTxErr() { fdbTxErrTotal.Add(1) }

// IncMCPTool bumps the call counter for a named MCP tool.
//
// Each tool has an independent total.
//
//	{"get_issue":2,"create_issue":1}
func IncMCPTool(tool string) { mcpToolCalls.Add(tool, 1) }

// IncMCPToolErr bumps the error counter for a named MCP tool.
//
// A failed tool call increments only its own error count.
//
//	{"get_issue":1}
func IncMCPToolErr(tool string) { mcpToolErrors.Add(tool, 1) }

// IncResolverMiss bumps the resolver miss counter for a named level.
//
// Each failed lookup increments its level independently.
//
//	{"scope":1}
func IncResolverMiss(level string) { resolverMisses.Add(level, 1) }

// IncAuditRecord bumps the per-verb successful-write counter.
//
// Each verb has its own total.
//
//	{"issue.created":1}
func IncAuditRecord(verb string) { auditRecords.Add(verb, 1) }

// IncAuditDropped bumps the per-(verb,stage) drop counter, where stage
// names the failure point: begin, head_read, hash, insert, head_write,
// commit.
//
// The metric joins the verb and stage with a colon.
//
//	{"issue.created:enqueue":1}
func IncAuditDropped(verb, stage string) { auditDropped.Add(verb+":"+stage, 1) }

// IncAuditSpilled bumps the per-verb counter of events the primary recorder
// refused and the outbox took instead.
//
// A spilled event is not dropped: it is owed to the ledger by the relay, and
// this counter is what says how many.
//
//	{"issue.created":1}
func IncAuditSpilled(verb string) { auditSpilled.Add(verb, 1) }

// auditBufferOverflow counts read-class events that found the in-process
// queue full and went to the outbox instead (TACK-506). Like a spilled
// event, an overflowed event is owed to the ledger by the relay, not lost.
var auditBufferOverflow = expvar.NewMap("tack_audit_buffer_overflow_total")

// IncAuditBufferOverflow bumps the per-verb overflow counter.
//
// Each verb has an independent overflow count.
//
//	{"issue.created":1}
func IncAuditBufferOverflow(verb string) { auditBufferOverflow.Add(verb, 1) }
