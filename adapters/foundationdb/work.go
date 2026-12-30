package foundationdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/telemetry"
)

var errIndexAlreadyServing = errors.New("serving search index is already")

// searchRetryDelay is how long a released work item waits before another
// claim can retry it.
const searchRetryDelay = 5 * time.Second

// SearchWorkStore persists generation-bound search work in FoundationDB.
type SearchWorkStore struct {
	db    fdb.Database
	clock clock.Clock
	// rotation advances for each Claim that finds pending buckets and
	// selects its starting position among the oldest ClaimBucketChoices
	// buckets. Workers sharing the store use the same counter for
	// consecutive and concurrent claims.
	rotation atomic.Int64
}

// NewSearchWorkStore creates the FoundationDB search work adapter and
// starts the claim rotation counter at the injected clock's current time in
// Unix nanoseconds.
//
// The clock also sets and checks claim leases.
//
//   - A claim can use the supplied clock to set its lease.
func NewSearchWorkStore(db fdb.Database, source clock.Clock) *SearchWorkStore {
	store := &SearchWorkStore{db: db, clock: source, rotation: atomic.Int64{}}
	store.rotation.Store(source.Now().UnixNano())

	return store
}

// InitializeSearchIndex records the serving physical index that every claim
// targets.
//
// Recording the same index again succeeds. The operation refuses to replace
// a different recorded index.
//
//   - A repeated request for "nodes-2" keeps that index.
func (s *Stores) InitializeSearchIndex(ctx context.Context, index string) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.initialize_index")(&operationErr)
	operationErr = s.initializeSearchIndex(ctx, index)

	return operationErr
}

func (s *Stores) initializeSearchIndex(ctx context.Context, index string) error {
	var err error
	if index == "" {
		return searchStorageError(
			ctx,
			"search.index.invalid",
			"record serving search index",
			uuid.Nil,
			errIndexNameIsRequired,
		)
	}

	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			current, readErr := transaction.Get(fdb.Key(searchIndexKey())).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read serving search index", readErr)
			}

			if len(current) != 0 && string(current) != index {
				wrapped := fmt.Errorf("%w %s", errIndexAlreadyServing, current)
				slog.ErrorContext(
					ctx,
					"foundationdb.initialize_search_index_failed",
					slog.Any("err", wrapped),
				)

				return wrapped
			}

			transaction.Set(fdb.Key(searchIndexKey()), []byte(index))

			return nil
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.index.record_failed",
			"record serving search index "+index,
			uuid.Nil,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(ctx, "search.index.recorded", slog.String("index", index))

	return nil
}
