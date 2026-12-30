package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// ReleaseModelRepair restores the record that claim replaced.
//
// It changes nothing when another claim changed the record after claim.
//
//   - A newer claim keeps its record.
func (s *SearchModelRepairStore) ReleaseModelRepair(
	ctx context.Context,
	claim searchdomain.ModelRepairClaim,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_model_repair.release")(&operationErr)
	operationErr = s.releaseModelRepair(ctx, claim)

	return operationErr
}

// UncountModelRepair removes the attempt that claim counted and keeps the
// episode start and claim time.
//
// It changes nothing and reports false when the stored record differs from
// claim.Record in model ID, episode start, attempt count, or claim time.
//
//   - A count of 3 can drop to 2.
func (s *SearchModelRepairStore) UncountModelRepair(
	ctx context.Context,
	claim searchdomain.ModelRepairClaim,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_model_repair.uncount")(&operationErr)
	uncounted, operationErr := s.uncountModelRepair(ctx, claim)

	return uncounted, operationErr
}

// ResetModelRepair deletes the record and returns it.
//
// It reports false when no record exists.
//
//   - A missing record returns false.
func (s *SearchModelRepairStore) ResetModelRepair(
	ctx context.Context,
) (searchdomain.ModelRepairRecord, bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_model_repair.reset")(&operationErr)
	record, found, operationErr := s.resetModelRepair(ctx)

	return record, found, operationErr
}

func (s *SearchModelRepairStore) releaseModelRepair(
	ctx context.Context,
	claim searchdomain.ModelRepairClaim,
) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			var stored searchModelRepairRecord
			found, readErr := readSearchRecord(ctx, transaction, searchModelRepairKey(), &stored)
			if readErr != nil || !found ||
				!sameModelRepairRecord(modelRepairRecordFor(stored), claim.Record) {
				return readErr
			}

			if !claim.PreviousFound {
				transaction.Clear(fdb.Key(searchModelRepairKey()))

				return nil
			}

			return writeSearchRecord(
				ctx,
				transaction,
				searchModelRepairKey(),
				storedModelRepairRecord(claim.Previous),
			)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.model_repair.release_failed",
			"release model repair for "+claim.Record.ModelID,
			uuid.Nil,
			err,
		)
	}

	return nil
}

func (s *SearchModelRepairStore) uncountModelRepair(
	ctx context.Context,
	claim searchdomain.ModelRepairClaim,
) (bool, error) {
	var uncounted bool
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			uncounted = false
			var stored searchModelRepairRecord
			found, readErr := readSearchRecord(ctx, transaction, searchModelRepairKey(), &stored)
			if readErr != nil || !found ||
				!sameModelRepairRecord(modelRepairRecordFor(stored), claim.Record) ||
				stored.Attempts < 1 {
				return readErr
			}

			stored.Attempts--
			uncounted = true

			return writeSearchRecord(ctx, transaction, searchModelRepairKey(), stored)
		},
	)
	if err != nil {
		return false, searchStorageError(
			ctx,
			"search.model_repair.uncount_failed",
			"uncount model repair for "+claim.Record.ModelID,
			uuid.Nil,
			err,
		)
	}

	return uncounted, nil
}

func (s *SearchModelRepairStore) resetModelRepair(
	ctx context.Context,
) (searchdomain.ModelRepairRecord, bool, error) {
	var record searchdomain.ModelRepairRecord
	var found bool
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			var stored searchModelRepairRecord
			var readErr error
			found, readErr = readSearchRecord(ctx, transaction, searchModelRepairKey(), &stored)
			if readErr != nil || !found {
				return readErr
			}

			record = modelRepairRecordFor(stored)
			transaction.Clear(fdb.Key(searchModelRepairKey()))

			return nil
		},
	)
	if err != nil {
		return record, false, searchStorageError(
			ctx,
			"search.model_repair.reset_failed",
			"reset model repair",
			uuid.Nil,
			err,
		)
	}

	return record, found, nil
}
