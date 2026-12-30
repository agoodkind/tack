package foundationdb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

const projectionPageSize = 100

// ScanProjections reads one bounded page of property definitions in key
// order.
//
// The cursor selects the next range of keys.
//
//   - A page can include a definition without a projection.
func (s *PropertyDefStore) ScanProjections(
	ctx context.Context,
	cursor string,
) ([]*node.PropertyDef, string, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.scan_projections")(&operationErr)
	defs, next, operationErr := s.scanProjections(ctx, cursor)

	return defs, next, operationErr
}

func (s *PropertyDefStore) scanProjections(
	ctx context.Context,
	cursor string,
) ([]*node.PropertyDef, string, error) {
	var defs []*node.PropertyDef
	var next string
	var err error
	logger := telemetry.L(ctx)
	reported := false
	defer func() {
		if err != nil && !reported {
			logger.ErrorContext(
				ctx,
				"search.projection.scan_failed",
				slog.String("err", err.Error()),
			)
		}

		if err != nil {
			err = node.LoggedProjectionError{Cause: err}
		}
	}()
	keyRange, err := fdb.PrefixRange(withPrefix(tuple.Tuple{keyPropertyDef}.Pack()))
	if err != nil {
		wrapped := fmt.Errorf("create property projection range: %w", err)
		logger.ErrorContext(
			ctx,
			"search.projection.scan_failed",
			slog.String("err", wrapped.Error()),
		)
		reported = true

		return nil, "", wrapped
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		key, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return nil, "", fmt.Errorf("decode property projection cursor: %w", decodeErr)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(key))
	}

	transaction, err := s.db.CreateTransaction()
	if err != nil {
		return nil, "", fmt.Errorf("create property projection transaction: %w", err)
	}
	defer transaction.Cancel()
	var items []fdb.KeyValue

	for {
		if err := ctx.Err(); err != nil {
			return nil, "", fmt.Errorf("scan property projections: %w", err)
		}

		items, err = transaction.GetRange(
			fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)},
			fdb.RangeOptions{Limit: projectionPageSize + 1},
		).GetSliceWithError()
		if err == nil {
			break
		}

		var databaseError fdb.Error
		if !errors.As(err, &databaseError) {
			return nil, "", fmt.Errorf("scan property projections: %w", err)
		}

		if err := transaction.OnError(databaseError).Get(); err != nil {
			return nil, "", fmt.Errorf("retry property projection scan: %w", err)
		}
	}

	hasMore := len(items) > projectionPageSize
	if hasMore {
		items = items[:projectionPageSize]
	}

	defs = make([]*node.PropertyDef, 0, len(items))
	for _, item := range items {
		var definition node.PropertyDef
		if err := json.Unmarshal(item.Value, &definition); err != nil {
			return nil, "", fmt.Errorf("decode scanned property definition: %w", err)
		}

		defs = append(defs, &definition)
	}

	if hasMore {
		next = base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key)
	}

	return defs, next, nil
}
