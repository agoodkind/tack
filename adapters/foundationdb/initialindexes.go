package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

func writeCreatePropertyIndexes(tr fdb.Transaction, current *node.Node, indexedProps []string) {
	for _, propName := range indexedProps {
		value, ok := current.Props[propName]
		if ok && len(value) > 0 {
			tr.Set(
				fdb.Key(
					nodeByPropertyKey(
						current.OrgID,
						current.NodeType,
						propName,
						encodePropertyValue(value),
						current.ID,
					),
				),
				[]byte{},
			)
		}
	}
}

func writeCreateIdempotency(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	record *node.IdempotencyRecord,
) error {
	if record == nil {
		return nil
	}

	key := fdb.Key(idempotencyKey(orgID, record.Key))
	existing, err := transaction.Get(key).Get()
	if err != nil {
		wrapped := fmt.Errorf("read idempotency key: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.idempotency.read_failed",
			slog.String("err", wrapped.Error()),
		)

		return loggedSearchError{err: wrapped}
	}

	if len(existing) > 0 {
		wrapped := fmt.Errorf("idempotency key already exists: %w", domain.ErrConflict)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.idempotency.conflict",
			slog.String("err", wrapped.Error()),
			slog.String("org_id", orgID.String()),
		)

		return loggedSearchError{err: wrapped}
	}

	encoded, err := json.Marshal(record)
	if err != nil {
		wrapped := fmt.Errorf("marshal idempotency record: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"node.idempotency.marshal_failed",
			slog.String("err", wrapped.Error()),
		)

		return loggedSearchError{err: wrapped}
	}

	transaction.Set(key, encoded)

	return nil
}
