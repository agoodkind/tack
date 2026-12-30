package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// SetProjectionIfNil atomically applies one declaration or accepts an equal
// one.
//
// A conflicting declaration prevents the write.
//
//   - An equal declaration leaves the projection unchanged.
func (s *PropertyDefStore) SetProjectionIfNil(
	ctx context.Context,
	definition *node.PropertyDef,
	projection node.SearchProjection,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.set_projection")(&operationErr)
	changed, operationErr := s.setProjectionIfNil(ctx, definition, projection)

	return changed, operationErr
}

func (s *PropertyDefStore) setProjectionIfNil(
	ctx context.Context,
	definition *node.PropertyDef,
	projection node.SearchProjection,
) (bool, error) {
	var changed bool
	var err error
	logger := telemetry.L(ctx)
	reported := false
	defer func() {
		if err != nil && !reported {
			logger.ErrorContext(
				ctx,
				"search.projection.set_failed",
				slog.String("err", err.Error()),
				slog.String("property_definition_id", definition.ID.String()),
			)
		}

		if err != nil {
			err = node.LoggedProjectionError{Cause: err}
		}
	}()
	changes, err := beginMutationAudit(ctx, definition.OrgID)
	if err != nil {
		return false, err
	}

	transaction, err := s.db.CreateTransaction()
	if err != nil {
		wrapped := fmt.Errorf("create property projection transaction: %w", err)
		logger.ErrorContext(
			ctx,
			"search.projection.set_failed",
			slog.String("err", wrapped.Error()),
			slog.String("property_definition_id", definition.ID.String()),
		)
		reported = true

		return false, wrapped
	}
	defer transaction.Cancel()

	for {
		reported = false
		if err := ctx.Err(); err != nil {
			return false, fmt.Errorf("set property projection %s: %w", definition.ID, err)
		}

		changes.startAttempt()
		changed, err = setProjectionInTransaction(ctx, transaction, definition, projection, changes)
		if err != nil {
			reported = true
		}

		if err == nil && changed {
			if commitErr := transaction.Commit().Get(); commitErr != nil {
				err = fmt.Errorf(
					"commit projection for property definition %s: %w",
					definition.ID,
					commitErr,
				)
			}
		}

		if err == nil {
			changes.finish(ctx)

			return changed, nil
		}

		var databaseError fdb.Error
		if !errors.As(err, &databaseError) {
			return false, err
		}

		if retryErr := transaction.OnError(databaseError).Get(); retryErr != nil {
			return false, fmt.Errorf("retry property projection %s: %w", definition.ID, retryErr)
		}
	}
}
