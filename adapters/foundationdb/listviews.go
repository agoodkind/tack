package foundationdb

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// List scans matching views across bounded page transactions and applies
// PropFilters and time bounds in-memory.
//
// The reader stops at the requested number of matches.
//
//   - A limit of 3 permits at most 3 matching views.
func (s *ViewStore) List(
	ctx context.Context,
	q node.ListQuery,
) ([]*node.View, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.view.list")(&operationErr)
	out, operationErr := s.list(ctx, q)

	return out, operationErr
}

const streamBufferSize = 64

// Stream reads matching views across bounded page transactions and sends
// each matching view on the returned channel as pages load.
//
// The caller can cancel the context to stop delivery.
//
//   - Two matching nodes produce two views on the channel.
func (s *ViewStore) Stream(
	ctx context.Context,
	query node.ListQuery,
) (<-chan node.StreamResult, error) {
	results := make(chan node.StreamResult, streamBufferSize)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "store.view.stream.panic", slog.Any("err", r))
			}
		}()
		defer close(results)
		ctx, span := telemetry.StartSpan(
			ctx,
			"store.view.stream",
			trace.WithSpanKind(trace.SpanKindInternal),
			trace.WithAttributes(
				attribute.String("org.id", query.OrgID.String()),
				attribute.String("node.type", query.NodeType),
			),
		)
		defer span.End()
		ctx = telemetry.WithTraceLogger(
			ctx,
			slog.String("org_id", query.OrgID.String()),
			slog.String("node_type", query.NodeType),
		)
		sent := 0
		err := s.forEachViewBatch(
			ctx,
			query,
			func(v *node.View) bool {
				select {
				case <-ctx.Done():
					return false
				case results <- node.StreamResult{View: v, Err: nil}:
					sent++

					return query.Limit <= 0 || sent < query.Limit
				}
			},
		)
		if err != nil {
			results <- node.StreamResult{View: nil, Err: err}

			return
		}
	}()

	return results, nil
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
