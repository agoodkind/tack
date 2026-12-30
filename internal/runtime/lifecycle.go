package runtime

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/telemetry"
)

func (g *Graph) pingSQL(ctx context.Context) error {
	if err := g.accounts.ping(ctx); err != nil {
		wrapped := fmt.Errorf("ping %s: %w", g.accounts.databaseName, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"runtime.sql_ping_failed",
			slog.String("backend", g.accounts.databaseName),
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}

// PingFoundationDB verifies that the FoundationDB stores can serve a
// request.
//
// The health check treats a nil error as a successful probe.
//
//	nil
func (g *Graph) PingFoundationDB(ctx context.Context) error {
	if err := g.fdbStores.Ping(ctx); err != nil {
		wrapped := fmt.Errorf("ping foundationdb: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"runtime.foundationdb_ping_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	return nil
}

// Close stops the delete resume loop and the search workers, then releases
// the search adapter, the audit runtime, and the SQL connection pool, in
// that order.
//
// Close waits for the workers before releasing their dependencies.
//
//	Effect: The graph releases its SQL connection pool.
func (g *Graph) Close() {
	if err := g.CloseContext(context.Background()); err != nil {
		slog.Error("runtime.close_failed", slog.String("err", err.Error()))
	}
}

// CloseContext stops the subtree delete resume loop, the model repair loop,
// and every search worker loop and waits for them before it closes the
// search adapter and the remaining dependencies.
//
// The caller supplies the context that bounds shutdown.
//
//	nil
func (g *Graph) CloseContext(ctx context.Context) error {
	g.stopDeleteResumer()
	g.stopSearchModelRepair()
	g.stopAuditReadRecovery()
	if g.searchCancel != nil {
		g.searchCancel()
	}

	if g.searchStarted {
		g.searchWorkers.Wait()
		telemetry.L(ctx).InfoContext(
			ctx,
			"search.worker.stopped",
			slog.Int("workers", len(g.search.workers)),
		)
	}

	var closeErr error
	if g.search.adapter != nil {
		if err := g.search.adapter.Close(ctx); err != nil {
			closeErr = fmt.Errorf("close search adapter: %w", err)
		}
	}

	g.audit.Close()
	if g.accounts.close != nil {
		g.accounts.close()
	}

	return closeErr
}
