package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/telemetry"
)

// RetiredSince returns when the first page of index was retired.
//
// The timestamp applies to one physical index.
//
//   - The first retirement can occur at midnight UTC.
func (s *SearchRebuildStore) RetiredSince(
	ctx context.Context,
	index string,
) (time.Time, bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.retired_since")(&operationErr)
	since, found, operationErr := s.retiredSince(ctx, index)

	return since, found, operationErr
}

// recordRetiredSince stores now as the first retirement time of index when
// no earlier time exists.
func recordRetiredSince(
	ctx context.Context,
	transaction fdb.Transaction,
	index string,
	now time.Time,
) error {
	if index == "" {
		return nil
	}

	existing, err := transaction.Get(fdb.Key(searchRetiredSinceKey(index))).Get()
	if err != nil {
		return searchReadFailure(ctx, "read retirement time of index "+index, err)
	}

	if len(existing) == 0 {
		transaction.Set(fdb.Key(searchRetiredSinceKey(index)), tuple.Tuple{now.UnixNano()}.Pack())
	}

	return nil
}

func (s *SearchRebuildStore) retiredSince(
	ctx context.Context,
	index string,
) (time.Time, bool, error) {
	var since time.Time
	var err error
	var encoded []byte
	err = transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			encoded, readErr = tr.Get(fdb.Key(searchRetiredSinceKey(index))).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read retirement time of index "+index, readErr)
			}

			return nil
		},
	)
	if err != nil {
		return since, false, searchStorageError(
			ctx,
			"search.rebuild.retired_since_failed",
			"read retirement time of index "+index,
			uuid.Nil,
			err,
		)
	}

	if len(encoded) == 0 {
		return since, false, nil
	}

	nanos, err := unpackCounter(ctx, encoded)
	if err != nil {
		return since, false, err
	}

	return time.Unix(0, nanos).UTC(), true, nil
}
