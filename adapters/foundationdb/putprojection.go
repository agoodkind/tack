package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// setProjectionInTransaction stores projection on one definition without a
// declaration. It writes the definition record, its property-name index
// entry, and the audit intent. It changes no projection digest and schedules
// no search work because the initial rollout runs before the first
// FoundationDB rebuild, and that rebuild reads the completed declarations.
func setProjectionInTransaction(
	ctx context.Context,
	transaction fdb.Transaction,
	definition *node.PropertyDef,
	projection node.SearchProjection,
	changes *mutationAudit,
) (bool, error) {
	var err error
	logger := telemetry.L(ctx)
	reported := false
	defer func() {
		if err != nil && !reported {
			logger.ErrorContext(
				ctx,
				"search.projection.transaction_failed",
				slog.String("err", err.Error()),
				slog.String("property_definition_id", definition.ID.String()),
			)
		}

		if err != nil {
			err = node.LoggedProjectionError{Cause: err}
		}
	}()
	key := fdb.Key(propertyDefKey(definition.OrgID, definition.ID))
	value, readErr := transaction.Get(key).Get()
	if readErr != nil {
		wrapped := fmt.Errorf("read property definition %s: %w", definition.ID, readErr)
		logger.ErrorContext(
			ctx,
			"search.projection.transaction_failed",
			slog.String("err", wrapped.Error()),
			slog.String("property_definition_id", definition.ID.String()),
		)
		reported = true

		return false, wrapped
	}

	if len(value) == 0 {
		return false, fmt.Errorf("%w %s no longer exists", errPropertyDefinition, definition.ID)
	}

	var current node.PropertyDef
	if decodeErr := json.Unmarshal(value, &current); decodeErr != nil {
		return false, fmt.Errorf("decode property definition %s: %w", definition.ID, decodeErr)
	}

	if current.OrgID != definition.OrgID || current.ID != definition.ID {
		return false, fmt.Errorf("%w %s identity changed", errPropertyDefinition, definition.ID)
	}

	if current.Search != nil {
		left, marshalErr := json.Marshal(current.Search)
		if marshalErr != nil {
			return false, fmt.Errorf("encode stored projection %s: %w", definition.ID, marshalErr)
		}

		right, marshalErr := json.Marshal(projection)
		if marshalErr != nil {
			return false, fmt.Errorf("encode manifest projection %s: %w", definition.ID, marshalErr)
		}

		if string(left) != string(right) {
			return false, fmt.Errorf(
				"property definition %s %w",
				definition.ID,
				errHasAConflictingProjection,
			)
		}

		return false, nil
	}

	current.Search = &projection
	encoded, marshalErr := json.Marshal(current)
	if marshalErr != nil {
		return false, fmt.Errorf("encode property definition %s: %w", definition.ID, marshalErr)
	}

	indexPropertyName(transaction, definition.OrgID, definition.ID, nil, &current)
	transaction.Set(key, encoded)

	return true, recordMetadataChange(
		ctx,
		transaction,
		changes,
		propertyDefTarget(current.ID, current.Name),
		value,
		encoded,
	)
}
