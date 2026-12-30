package foundationdb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

func reconcilePropertyIndexes(
	transaction fdb.Transaction,
	current *node.Node,
	oldProps map[string]json.RawMessage,
	indexedProps []string,
) {
	for _, propName := range indexedProps {
		oldValue, newValue := oldProps[propName], current.Props[propName]
		if bytes.Equal(oldValue, newValue) {
			continue
		}

		if len(oldValue) > 0 {
			transaction.Clear(
				fdb.Key(
					nodeByPropertyKey(
						current.OrgID,
						current.NodeType,
						propName,
						encodePropertyValue(oldValue),
						current.ID,
					),
				),
			)
		}

		if len(newValue) > 0 {
			transaction.Set(
				fdb.Key(
					nodeByPropertyKey(
						current.OrgID,
						current.NodeType,
						propName,
						encodePropertyValue(newValue),
						current.ID,
					),
				),
				[]byte{},
			)
		}
	}
}

// writeNodeRecords writes the node and resolution records of current inside
// tr. It writes the view record when view is not nil and returns the encoded
// node record.
func writeNodeRecords(
	ctx context.Context,
	transaction fdb.Transaction,
	current *node.Node,
	view *node.View,
) ([]byte, error) {
	encodedNode, err := json.Marshal(current)
	if err != nil {
		wrapped := fmt.Errorf("marshal node %s: %w", current.ID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.marshal_failed",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", current.ID.String()),
		)

		return nil, loggedSearchError{err: wrapped}
	}

	if sizeErr := domain.CheckValueSize("node", len(encodedNode)); sizeErr != nil {
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.value_too_large",
			slog.String("err", sizeErr.Error()),
			slog.String("node_id", current.ID.String()),
			slog.String("record_kind", "node"),
			slog.Int("actual_bytes", len(encodedNode)),
		)

		return nil, loggedSearchError{err: sizeErr}
	}

	transaction.Set(
		fdb.Key(nodeInstanceKey(current.OrgID, current.NodeType, current.ID)),
		encodedNode,
	)
	encodedResolve, err := json.Marshal(&node.Resolve{
		OrgID:    current.OrgID,
		NodeType: current.NodeType,
	})
	if err != nil {
		wrapped := fmt.Errorf("marshal node resolution %s: %w", current.ID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.resolve.marshal_failed",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", current.ID.String()),
		)

		return nil, loggedSearchError{err: wrapped}
	}

	transaction.Set(fdb.Key(nodeResolveKey(current.ID)), encodedResolve)
	if view != nil {
		encodedView, err := json.Marshal(view)
		if err != nil {
			wrapped := fmt.Errorf("marshal node view %s: %w", current.ID, err)
			telemetry.L(ctx).ErrorContext(
				ctx,
				"node.view.marshal_failed",
				slog.String("err", wrapped.Error()),
				slog.String("node_id", current.ID.String()),
			)

			return nil, loggedSearchError{err: wrapped}
		}

		if sizeErr := domain.CheckValueSize("view", len(encodedView)); sizeErr != nil {
			telemetry.L(ctx).ErrorContext(
				ctx,
				"node.value_too_large",
				slog.String("err", sizeErr.Error()),
				slog.String("node_id", current.ID.String()),
				slog.String("record_kind", "view"),
				slog.Int("actual_bytes", len(encodedView)),
			)

			return nil, loggedSearchError{err: sizeErr}
		}

		transaction.Set(
			fdb.Key(nodeViewKey(current.OrgID, current.NodeType, current.ID)),
			encodedView,
		)
	}

	return encodedNode, nil
}
