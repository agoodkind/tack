package audit

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	coreaudit "goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/telemetry"
)

// Notarizer periodically signs an Ed25519 Merkle root of the per-shard chain
// heads and inserts audit.notarizations. This checkpoint verifies earlier
// chain history against the signed heads.
type Notarizer struct {
	tidb   *sql.DB
	signer ed25519.PrivateKey
	keyID  string
	host   string
	period time.Duration

	stop    chan struct{}
	stopped chan struct{}

	lastAt atomic.Int64 // unix seconds of the last successful run
}

// NotarizerConfig configures the signing key, host claim, and run interval.
type NotarizerConfig struct {
	// SigningKeyPath selects a PEM-encoded Ed25519 private key. Generate it
	// with `openssl genpkey -algorithm ed25519 -out audit-signing.pem`.
	SigningKeyPath string
	// SigningHost records an unsigned host claim for signer reports, not proof
	// of origin (TACK-437). An empty value remains empty in storage.
	SigningHost string
	// Period is how often the notarizer runs. Defaults to 60s.
	Period time.Duration
}

// Start launches the notarizer loop.
//
// Repeated calls return immediately.
//
//	"audit.notarizer"
func (n *Notarizer) Start(ctx context.Context) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "audit.notarizer.panic", slog.Any("err", r))
			}
		}()
		n.loop(ctx)
	}()
}

// Close stops the notarizer loop.
//
// Repeated calls leave the loop stopped.
//
//	nil
func (n *Notarizer) Close() error {
	select {
	case <-n.stop:
	default:
		close(n.stop)
	}

	<-n.stopped

	return nil
}

// LastNotarizedUnix returns the unix-second timestamp of the most recent
// successful run.
//
// Zero means no run has succeeded yet.
//
//	1735689600
func (n *Notarizer) LastNotarizedUnix() int64 { return n.lastAt.Load() }

func (n *Notarizer) loop(ctx context.Context) {
	ctx = telemetry.WithTraceLogger(ctx, slog.String("worker", "audit.notarizer"))
	defer close(n.stopped)
	ticker := time.NewTicker(n.period)
	defer ticker.Stop()
	// Attempt the first notarization before waiting for the ticker.
	n.runOnce(ctx)

	for {
		select {
		case <-n.stop:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			n.runOnce(ctx)
		}
	}
}

func (n *Notarizer) runOnce(ctx context.Context) {
	ctx, span := telemetry.StartSpan(
		ctx,
		"audit.notarizer.run_once",
		trace.WithSpanKind(trace.SpanKindInternal),
	)
	defer span.End()

	start := clock.Now()
	heads, err := n.readHeads(ctx)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		telemetry.L(ctx).Error("audit.notarizer.scan_failed", slog.String("err", err.Error()))

		return
	}

	span.SetAttributes(attribute.Int("audit.notarizer.org_count", len(heads)))

	for orgID, list := range heads {
		root, manifest := coreaudit.MerkleAndManifest(list)
		sig := ed25519.Sign(n.signer, root)
		if err := n.writeNotarization(ctx, orgID, root, manifest, sig); err != nil {
			span.RecordError(err)
			telemetry.L(ctx).Error(
				"audit.notarizer.insert_failed",
				slog.String("org_id", orgID.String()),
				slog.String("err", err.Error()),
			)

			continue
		}

		telemetry.L(ctx).Info(
			"audit.notarizer.signed",
			slog.String("org_id", orgID.String()),
			slog.String("merkle_root", hex.EncodeToString(root)),
			slog.Int("shard_count", len(list)),
			slog.String("key_id", n.keyID),
			slog.String("signing_host", n.host),
			slog.Int64("duration_ms", clock.Since(start).Milliseconds()),
		)
	}

	span.SetStatus(codes.Ok, "ok")
	span.SetAttributes(
		attribute.Int64("audit.notarizer.duration_ms", clock.Since(start).Milliseconds()),
	)
	n.lastAt.Store(clock.Now().Unix())
}
