package foundationdb

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

const searchClaimScanLimit = 32

func (s *SearchWorkStore) claimBucket(
	ctx context.Context,
	class searchdomain.WorkClass,
	bucket int,
	owner string,
	lease time.Duration,
) (searchdomain.Work, bool, error) {
	var selected searchdomain.Work
	claimed := false
	// A bucket without claimable work returns nil from the closure. The
	// transaction then commits the clears of stale age keys.
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			scope, err := readClaimScope(ctx, transaction)
			if err != nil {
				return err
			}

			if scope.rebuilding && scope.rebuild.Paused && class != searchdomain.WorkClassRebuild {
				return nil
			}

			keyRange, err := fdb.PrefixRange(searchAgePrefix(string(class), bucket))
			if err != nil {
				return searchReadFailure(
					ctx,
					"create search age range for bucket "+strconv.Itoa(bucket),
					err,
				)
			}

			items, err := transaction.GetRange(
				keyRange,
				fdb.RangeOptions{Limit: searchClaimScanLimit},
			).GetSliceWithError()
			if err != nil {
				return searchReadFailure(ctx, "read search age bucket "+strconv.Itoa(bucket), err)
			}

			selected, claimed, err = s.claimFirstItem(
				ctx,
				transaction,
				class,
				bucket,
				owner,
				lease,
				scope,
				items,
			)

			return err
		},
	)
	var none searchdomain.Work
	if err != nil {
		if errors.Is(err, searchdomain.ErrNoServingIndex) {
			return none, false, err
		}

		return none, false, searchStorageError(
			ctx,
			"search.work.claim_failed",
			"claim search work in bucket "+strconv.Itoa(bucket),
			uuid.Nil,
			err,
		)
	}

	if !claimed {
		return none, false, nil
	}

	return selected, true, nil
}

func (s *SearchWorkStore) claimWorkItem(
	ctx context.Context,
	transaction fdb.Transaction,
	class searchdomain.WorkClass,
	owner string,
	lease time.Duration,
	scope claimScope,
	record searchWorkRecord,
) (searchdomain.Work, bool, error) {
	var none searchdomain.Work
	bucket := searchBucket(record.OrgID, record.NodeID)
	claimKey := searchClaimKey(string(class), bucket, record.OrgID, record.NodeID)
	target, mirror, claimable := scope.targets(class)
	if !claimable {
		dropSearchWork(transaction, class, record)

		return none, false, nil
	}

	desired, err := readSearchCounter(
		ctx,
		transaction,
		desiredGenerationKey(class, record.OrgID, record.NodeID),
	)
	if err != nil {
		return none, false, err
	}

	if desired != record.Generation {
		dropSearchWork(transaction, class, record)

		return none, false, nil
	}

	waiting, err := projectionGate(ctx, transaction, s.clock.Now(), class, record)
	if err != nil || waiting {
		return none, false, err
	}

	var claim searchClaimRecord
	found, err := readSearchRecord(ctx, transaction, claimKey, &claim)
	if err != nil {
		return none, false, err
	}

	now := s.clock.Now()
	if found && claim.Generation == record.Generation && claim.Target == target &&
		claim.Mirror == mirror &&
		claim.LeaseUntil.After(now) {
		return none, false, nil
	}

	claim = searchClaimRecord{
		Owner:      owner,
		Generation: record.Generation,
		LeaseUntil: now.Add(lease),
		Target:     target,
		Mirror:     mirror,
	}
	if err := writeSearchRecord(ctx, transaction, claimKey, claim); err != nil {
		return none, false, err
	}

	progress, err := s.readProgress(ctx, transaction, class, record)
	if err != nil {
		return none, false, err
	}

	return searchdomain.Work{
		OrgID:      record.OrgID,
		NodeID:     record.NodeID,
		Generation: record.Generation,
		Revision:   strconv.FormatInt(record.Revision, 10),
		Projection: progress.Projection,
		Cursor:     progress.Cursor,
		Ordinal:    progress.Ordinal,
		Phase:      searchdomain.WorkPhase(progress.Phase),
		Deleted:    record.Deleted,
		EnqueuedAt: record.EnqueuedAt,
		Owner:      owner,
		LeaseUntil: claim.LeaseUntil,
		Class:      class,
		Target:     target,
		Mirror:     mirror,
	}, true, nil
}
