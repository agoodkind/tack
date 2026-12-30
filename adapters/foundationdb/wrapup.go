package foundationdb

import (
	"bytes"
	"context"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// FinishRebuild ends the replacement after the retiring or failed index was
// deleted.
//
// It clears the replacement record, the retirement time of the deleted
// index, and the rebuild work item. Another replacement may begin.
//
//   - The completed replacement releases its lease.
func (s *SearchRebuildStore) FinishRebuild(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.finish")(&operationErr)
	operationErr = s.finishRebuild(ctx, work, read)

	return operationErr
}

// sameRebuild reports whether two reads observed the same replacement step.
func sameRebuild(left, right searchdomain.Rebuild) bool {
	return left.ID == right.ID && left.State == right.State &&
		left.Initiation.OperationID == right.Initiation.OperationID &&
		left.Initiation.ActorID == right.Initiation.ActorID &&
		bytes.Equal(left.Initiation.Operation, right.Initiation.Operation) &&
		left.Generation == right.Generation &&
		left.ScanCursor == right.ScanCursor &&
		left.VerifyCursor == right.VerifyCursor &&
		left.ScanComplete == right.ScanComplete &&
		left.Paused == right.Paused &&
		left.PausedAt.Equal(right.PausedAt)
}

func (s *SearchRebuildStore) finishRebuild(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
) error {
	var err error
	deleted := read.SourceIndex
	if read.State == searchdomain.RebuildFailed {
		deleted = read.TargetIndex
	}

	err = s.rebuildStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, record searchWorkRecord) error {
			if err := appendRebuildResult(ctx, transaction, read, s.work.clock.Now()); err != nil {
				return err
			}

			transaction.Clear(fdb.Key(searchRebuildKey()))
			transaction.Clear(fdb.Key(searchRetiredSinceKey(deleted)))
			clearSearchWork(transaction, work, record)

			return nil
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rebuild.finish_failed",
			"finish index replacement "+read.ID.String(),
			uuid.Nil,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.rebuild.finished",
		slog.String("rebuild_id", read.ID.String()),
		slog.String("state", string(read.State)),
		slog.String("deleted_index", deleted),
		slog.String("failure", read.Failure),
	)

	return nil
}

// rebuildStep verifies the rebuild claim and the stored state the worker
// read, then applies step in the same transaction. step receives the
// verified rebuild work record.
func (s *SearchRebuildStore) rebuildStep(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
	step func(fdb.Transaction, searchWorkRecord) error,
) error {
	return transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.work.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			stored, found, err := readRebuild(ctx, transaction)
			if err != nil {
				return err
			}

			if !found || !sameRebuild(stored, read) {
				return searchdomain.ErrWorkChanged
			}

			return step(transaction, record)
		},
	)
}
