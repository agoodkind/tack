package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
	"goodkind.io/tack/core/telemetry"
)

// SearchAccessRolloutStore persists access policy rollouts in FoundationDB.
// Each rollout step runs under a claimed rollout work item.
type SearchAccessRolloutStore struct {
	db       fdb.Database
	work     *SearchWorkStore
	policies *searchaccess.PolicySet
}

var (
	_ searchdomain.AccessRolloutStore = (*SearchAccessRolloutStore)(nil)
	_ searchdomain.AccessStateReader  = (*SearchAccessRolloutStore)(nil)
)

// NewSearchAccessRolloutStore creates the rollout store.
//
// work verifies claims and supplies the injected clock.
//
//   - A rollout can track one authority during a policy change.
func NewSearchAccessRolloutStore(
	db fdb.Database,
	work *SearchWorkStore,
	policies *searchaccess.PolicySet,
) *SearchAccessRolloutStore {
	return &SearchAccessRolloutStore{db: db, work: work, policies: policies}
}

// Current returns the rollout state of authorityID.
//
// The authority scopes the lookup to one policy rollout.
//
//   - The record can identify a candidate version.
func (s *SearchAccessRolloutStore) Current(
	ctx context.Context,
	authorityID uuid.UUID,
) (searchdomain.AccessRollout, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rollout.current")(&operationErr)
	rollout, operationErr := s.current(ctx, authorityID)

	return rollout, operationErr
}

// ActiveAccessVersion returns the version that serves new sessions of
// authorityID.
//
// It also wraps [searchdomain.ErrEngineUnavailable] when the error is
// FoundationDB error 1031 or [context.DeadlineExceeded].
//
//   - A new session uses the active version.
func (s *SearchAccessRolloutStore) ActiveAccessVersion(
	ctx context.Context,
	authorityID uuid.UUID,
) (string, error) {
	rollout, err := s.Current(ctx, authorityID)
	if err != nil {
		return "", classifySearchTimeout(err)
	}

	return rollout.ActiveVersion, nil
}

func (s *SearchAccessRolloutStore) current(
	ctx context.Context,
	authorityID uuid.UUID,
) (searchdomain.AccessRollout, error) {
	var rollout searchdomain.AccessRollout
	var err error
	var record searchRolloutRecord
	err = transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			record, readErr = readRollout(ctx, tr, authorityID)

			return readErr
		},
	)
	if err != nil {
		return rollout, searchStorageError(
			ctx,
			"search.rollout.read_failed",
			"read access rollout of authority "+authorityID.String(),
			uuid.Nil,
			err,
		)
	}

	return record.rollout(), nil
}
