package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// ViewStore implements node.Reader using the node_view materialized records.
// All reads go through node_view keys; the service layer does not read the
// primary node_instance records directly.
type ViewStore struct {
	db fdb.Database
}

func NewViewStore(db fdb.Database) *ViewStore {
	return &ViewStore{db: db}
}

// Get resolves the node by ID via the global resolve record, then fetches its
// materialized view. No org context required from the caller.
func (s *ViewStore) Get(ctx context.Context, nodeID uuid.UUID) (view *node.View, err error) {
	defer telemetry.FDBOp(ctx, "store.view.get")(&err)
	val, err := s.db.ReadTransact(func(tr fdb.ReadTransaction) (any, error) {
		resolveBytes, err := tr.Get(fdb.Key(nodeResolveKey(nodeID))).Get()
		if err != nil || len(resolveBytes) == 0 {
			return nil, err
		}

		var resolve node.Resolve
		if err := json.Unmarshal(resolveBytes, &resolve); err != nil {
			return nil, fmt.Errorf("unmarshal resolve: %w", err)
		}

		return tr.Get(fdb.Key(nodeViewKey(resolve.OrgID, resolve.NodeType, nodeID))).Get()
	})
	if err != nil {
		return nil, fmt.Errorf("view get: %w", classifyStorageTimeout(err))
	}

	b, ok := val.([]byte)
	if !ok || len(b) == 0 {
		return nil, nil
	}

	var v node.View
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("unmarshal view: %w", err)
	}

	return &v, nil
}

// Resolve returns the org / type context for any node UUID.
func (s *ViewStore) Resolve(
	ctx context.Context,
	nodeID uuid.UUID,
) (r *node.Resolve, err error) {
	defer telemetry.FDBOp(ctx, "store.view.resolve")(&err)
	key := fdb.Key(nodeResolveKey(nodeID))
	var result *node.Resolve
	_, err = s.db.ReadTransact(func(tr fdb.ReadTransaction) (any, error) {
		b := tr.Get(key).MustGet()
		if len(b) == 0 {
			return nil, domain.ErrNotFound
		}

		var r node.Resolve
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("unmarshal resolve: %w", err)
		}

		result = &r

		return nil, nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

// List scans matching views across bounded page transactions and applies
// PropFilters and time bounds in-memory.
func (s *ViewStore) List(
	ctx context.Context,
	q node.ListQuery,
) ([]*node.View, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.view.list")(&operationErr)
	out, operationErr := s.list(ctx, q)

	return out, operationErr
}

// Stream reads matching views across bounded page transactions and sends each
// matching view on the returned channel as pages load.
func (s *ViewStore) Stream(
	ctx context.Context,
	q node.ListQuery,
) (<-chan node.StreamResult, error) {
	ch := make(chan node.StreamResult, 64)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "store.view.stream.panic", slog.Any("err", r))
			}
		}()
		defer close(ch)
		ctx, span := telemetry.StartSpan(
			ctx,
			"store.view.stream",
			trace.WithSpanKind(trace.SpanKindInternal),
			trace.WithAttributes(
				attribute.String("org.id", q.OrgID.String()),
				attribute.String("node.type", q.NodeType),
			),
		)
		defer span.End()
		ctx = telemetry.WithTraceLogger(
			ctx,
			slog.String("org_id", q.OrgID.String()),
			slog.String("node_type", q.NodeType),
		)
		sent := 0
		err := s.forEachViewBatch(
			ctx,
			q,
			func(v *node.View) bool {
				select {
				case <-ctx.Done():
					return false
				case ch <- node.StreamResult{View: v, Err: nil}:
					sent++

					return q.Limit <= 0 || sent < q.Limit
				}
			},
		)
		if err != nil {
			ch <- node.StreamResult{View: nil, Err: err}
			return
		}
	}()

	return ch, nil
}

func (s *ViewStore) list(
	ctx context.Context,
	query node.ListQuery,
) ([]*node.View, error) {
	var out []*node.View
	err := s.forEachViewBatch(
		ctx,
		query,
		func(v *node.View) bool {
			out = append(out, v)

			return query.Limit <= 0 || len(out) < query.Limit
		},
	)
	if err != nil {
		return nil, err
	}

	return out, nil
}
