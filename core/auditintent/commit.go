package auditintent

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// OperationID creates and stores a UUIDv7 ID when the nearest slot on ctx
// does not have one.
//
// It returns the stored ID, or [uuid.Nil] and an error if creation fails. It
// returns [uuid.Nil] without an error when ctx does not have a slot.
//
//	"01950000-0000-7000-8000-000000000001"
func OperationID(ctx context.Context) (uuid.UUID, error) {
	current, _ := ctx.Value(slotKey{}).(*slot)
	if current == nil {
		return uuid.Nil, nil
	}

	current.mu.Lock()
	defer current.mu.Unlock()
	if current.operationID != uuid.Nil {
		return current.operationID, nil
	}

	operationID, err := uuid.NewV7()
	if err != nil {
		slog.ErrorContext(
			ctx,
			"audit.intent_operation_id_failed",
			slog.String("tool", current.tool),
			slog.String("err", err.Error()),
		)

		return uuid.Nil, fmt.Errorf("create the operation ID of tool %s: %w", current.tool, err)
	}

	current.operationID = operationID

	return operationID, nil
}

// Commit marks the slot committed after a transaction wrote change events.
//
// The transaction marks success on the shared slot.
//
//	Committed: true
func Commit(ctx context.Context) {
	current, _ := ctx.Value(slotKey{}).(*slot)
	if current == nil {
		return
	}

	current.mu.Lock()
	defer current.mu.Unlock()
	current.committed = true
}

// Committed reports whether Commit marked the nearest slot on ctx as
// committed.
//
// It returns false when ctx does not have a slot.
//
//	false
func Committed(ctx context.Context) bool {
	current, _ := ctx.Value(slotKey{}).(*slot)
	if current == nil {
		return false
	}

	current.mu.Lock()
	defer current.mu.Unlock()

	return current.committed
}
