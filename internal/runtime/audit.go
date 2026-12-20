package runtime

import (
	"context"

	"goodkind.io/tack/internal/audit"
)

type auditRuntime struct {
	Recorder audit.Recorder
}

// buildAuditRuntime configures the audit Recorder for one runtime graph.
// The graph's auth middleware and MCP handler use this recorder. Graph.Close
// does not change another graph's recorder (TACK-583). The server does not
// open ledger read or redaction connections. Only host operator commands
// read or redact the ledger.
func buildAuditRuntime(
	ctx context.Context,
	spill audit.OutboxAppender,
) (auditRuntime, error) {
	return buildTiDBAuditRuntime(ctx, spill)
}

func (r auditRuntime) Close() {
	switch c := r.Recorder.(type) {
	case interface{ Close() error }:
		_ = c.Close()
	case interface{ Close() }:
		c.Close()
	}
}
