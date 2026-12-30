package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// replacementIndexPrefix starts the name of every replacement index. The
// name suffix is the replacement's UUIDv7.
const replacementIndexPrefix = "node-pages-"

// SearchRebuildStore persists the one index replacement in FoundationDB.
// Each step runs under a claimed rebuild work item.
type SearchRebuildStore struct {
	db       fdb.Database
	work     *SearchWorkStore
	sessions *SearchSessionStore
}

var _ searchdomain.RebuildStore = (*SearchRebuildStore)(nil)

// NewSearchRebuildStore creates the replacement store.
//
// work verifies claims and supplies the injected clock. sessions deletes
// the sessions of a retiring index.
//
//   - A worker can verify documents in a replacement index.
func NewSearchRebuildStore(
	db fdb.Database,
	work *SearchWorkStore,
	sessions *SearchSessionStore,
) *SearchRebuildStore {
	return &SearchRebuildStore{db: db, work: work, sessions: sessions}
}

// CurrentRebuild returns the one replacement and whether it exists.
//
// The caller checks the presence flag before using the record.
//
//   - A missing replacement returns false.
func (s *SearchRebuildStore) CurrentRebuild(
	ctx context.Context,
) (searchdomain.Rebuild, bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.current")(&operationErr)
	rebuild, found, operationErr := s.currentRebuild(ctx)

	return rebuild, found, operationErr
}

func (s *SearchRebuildStore) currentRebuild(
	ctx context.Context,
) (searchdomain.Rebuild, bool, error) {
	var rebuild searchdomain.Rebuild
	var found bool
	err := transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			rebuild, found, readErr = readRebuild(ctx, tr)

			return readErr
		},
	)
	if err != nil {
		return rebuild, false, searchStorageError(
			ctx,
			"search.rebuild.read_failed",
			"read index replacement",
			uuid.Nil,
			err,
		)
	}

	return rebuild, found, nil
}
