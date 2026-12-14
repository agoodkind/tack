package audit

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/telemetry"
)

// Notarizer periodically signs an Ed25519 Merkle root of the per-shard chain
// heads and inserts audit.notarizations. This checkpoint verifies earlier
// chain history against the signed heads. The audit_writer_app role reads
// chain heads and inserts notarizations under the migration grants.
type Notarizer struct {
	pool   *pgxpool.Pool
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
	// The caller can disable notarization by omitting this configuration;
	// NewNotarizer requires a nonempty path.
	SigningKeyPath string
	// SigningHost records an unsigned host claim for signer reports, not proof
	// of origin (TACK-437). An empty value remains empty in storage.
	SigningHost string
	// Period is how often the notarizer runs. Defaults to 60s.
	Period time.Duration
}

// NewNotarizer parses the signing key and connects via the audit_writer DSN.
// The same role used by YBRecorder is reused; chain_heads + notarizations
// are both writable by audit_writer per migration grants.
func NewNotarizer(ctx context.Context, dsn string, cfg NotarizerConfig) (*Notarizer, error) {
	if cfg.SigningKeyPath == "" {
		return nil, errors.New("audit notarizer: SigningKeyPath required")
	}

	if dsn == "" {
		return nil, errors.New("audit notarizer: AUDIT_WRITER_DSN required")
	}

	priv, keyID, err := loadEd25519Key(cfg.SigningKeyPath)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("audit notarizer pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("audit notarizer ping: %w", err)
	}

	period := cfg.Period
	if period <= 0 {
		period = 60 * time.Second
	}

	return &Notarizer{
		pool:    pool,
		tidb:    nil,
		signer:  priv,
		keyID:   keyID,
		host:    cfg.SigningHost,
		period:  period,
		stop:    make(chan struct{}),
		stopped: make(chan struct{}),
		lastAt:  atomic.Int64{},
	}, nil
}

// Start launches the notarizer loop. Idempotent calls return immediately.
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

func (n *Notarizer) loop(ctx context.Context) {
	ctx = telemetry.WithTraceLogger(ctx, slog.String("worker", "audit.notarizer"))
	defer close(n.stopped)
	t := time.NewTicker(n.period)
	defer t.Stop()
	// Attempt the first notarization before waiting for the ticker.
	n.runOnce(ctx)

	for {
		select {
		case <-n.stop:
			return
		case <-ctx.Done():
			return
		case <-t.C:
			n.runOnce(ctx)
		}
	}
}

// Close stops the loop. Idempotent.
func (n *Notarizer) Close() error {
	select {
	case <-n.stop:
	default:
		close(n.stop)
	}

	<-n.stopped
	if n.pool != nil {
		n.pool.Close()
	}

	return nil
}

// LastNotarizedUnix returns the unix-second timestamp of the most recent
// successful run. Zero means no run has succeeded yet.
func (n *Notarizer) LastNotarizedUnix() int64 { return n.lastAt.Load() }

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
		root, manifest := merkleAndManifest(list)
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
