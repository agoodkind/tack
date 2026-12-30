package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// searchModelRepairRecord is the stored form of the one model repair record.
type searchModelRepairRecord struct {
	ModelID        string    `json:"model_id"`
	EpisodeStarted time.Time `json:"episode_started"`
	Attempts       int       `json:"attempts"`
	LastAttempt    time.Time `json:"last_attempt"`
}

// SearchModelRepairStore persists the model repair record under one key.
// Every Tack process claims repair attempts through it.
type SearchModelRepairStore struct {
	db fdb.Database
}

var _ searchdomain.ModelRepairStore = (*SearchModelRepairStore)(nil)

// SearchModelRepairs constructs the model repair store on the shared
// connection.
//
// The store counts attempts within a repair episode.
//
//   - The store can track attempts for one model.
func (s *Stores) SearchModelRepairs() *SearchModelRepairStore {
	return &SearchModelRepairStore{db: s.db}
}

// ClaimModelRepair counts one attempt for request.ModelID in one
// transaction.
//
// A stored record for another model is deleted, and the claim starts a new
// episode. The claim is refused when the episode already has
// request.MaxAttempts attempts or when the previous attempt is younger than
// request.Spacing.
//
//   - The first attempt sets the count to 1.
func (s *SearchModelRepairStore) ClaimModelRepair(
	ctx context.Context,
	request searchdomain.ModelRepairRequest,
) (searchdomain.ModelRepairClaim, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_model_repair.claim")(&operationErr)
	claim, operationErr := s.claimModelRepair(ctx, request)

	return claim, operationErr
}

func (s *SearchModelRepairStore) claimModelRepair(
	ctx context.Context,
	request searchdomain.ModelRepairRequest,
) (searchdomain.ModelRepairClaim, error) {
	var claim searchdomain.ModelRepairClaim
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			claim = searchdomain.ModelRepairClaim{
				Granted: false,
				Record: searchdomain.ModelRepairRecord{
					ModelID:        "",
					EpisodeStarted: time.Time{},
					Attempts:       0,
					LastAttempt:    time.Time{},
				},
				Previous: searchdomain.ModelRepairRecord{
					ModelID:        "",
					EpisodeStarted: time.Time{},
					Attempts:       0,
					LastAttempt:    time.Time{},
				},
				PreviousFound: false,
				Replaced:      "",
			}
			var stored searchModelRepairRecord
			found, readErr := readSearchRecord(ctx, transaction, searchModelRepairKey(), &stored)
			if readErr != nil {
				return readErr
			}

			if found && stored.ModelID != request.ModelID {
				claim.Replaced = stored.ModelID
				found = false
			}

			next := searchModelRepairRecord{
				ModelID:        request.ModelID,
				EpisodeStarted: request.Now,
				Attempts:       1,
				LastAttempt:    request.Now,
			}
			if found {
				claim.Previous, claim.PreviousFound = modelRepairRecordFor(stored), true
				if stored.Attempts >= request.MaxAttempts ||
					request.Now.Sub(stored.LastAttempt) < request.Spacing {
					claim.Record = claim.Previous

					return nil
				}

				next = searchModelRepairRecord{
					ModelID:        stored.ModelID,
					EpisodeStarted: stored.EpisodeStarted,
					Attempts:       stored.Attempts + 1,
					LastAttempt:    request.Now,
				}
			}

			claim.Granted, claim.Record = true, modelRepairRecordFor(next)

			return writeSearchRecord(ctx, transaction, searchModelRepairKey(), next)
		},
	)
	if err != nil {
		return claim, searchStorageError(
			ctx,
			"search.model_repair.claim_failed",
			"claim model repair for "+request.ModelID,
			uuid.Nil,
			err,
		)
	}

	return claim, nil
}
