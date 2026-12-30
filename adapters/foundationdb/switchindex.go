package foundationdb

import (
	"context"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// AdvanceRebuild replaces the replacement state the worker read with next.
//
// The transaction verifies the rebuild claim and requires the stored state
// to equal read. A worker that read an older step writes nothing.
//
//   - A successful checkpoint stores the next cursor.
func (s *SearchRebuildStore) AdvanceRebuild(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
	next searchdomain.Rebuild,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.advance")(&operationErr)
	operationErr = s.advanceRebuild(ctx, work, read, next)

	return operationErr
}

// CompleteSwitch records the target as the serving index after the public
// alias selects it, resumes claims, and starts retiring the source.
//
// After this transaction commits, new sessions and new claims use the new
// index.
//
//   - The target becomes the serving index.
func (s *SearchRebuildStore) CompleteSwitch(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.complete_switch")(&operationErr)
	operationErr = s.completeSwitch(ctx, work, read)

	return operationErr
}

func (s *SearchRebuildStore) advanceRebuild(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
	next searchdomain.Rebuild,
) error {
	err := s.rebuildStep(
		ctx,
		work,
		read,
		func(tr fdb.Transaction, _ searchWorkRecord) error {
			next.Initiation = read.Initiation

			return writeSearchRecord(ctx, tr, searchRebuildKey(), rebuildRecordFor(next))
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rebuild.advance_failed",
			"advance index replacement "+read.ID.String(),
			uuid.Nil,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.rebuild.advanced",
		slog.String("rebuild_id", read.ID.String()),
		slog.String("state", string(next.State)),
		slog.Bool("paused", next.Paused),
	)

	return nil
}

func (s *SearchRebuildStore) completeSwitch(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
) error {
	err := s.rebuildStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, _ searchWorkRecord) error {
			if read.State != searchdomain.RebuildSwitching {
				return searchdomain.ErrWorkChanged
			}

			transaction.Set(fdb.Key(searchIndexKey()), []byte(read.TargetIndex))
			next := read
			next.State, next.Paused, next.VerifyCursor = searchdomain.RebuildRetiring, false, ""

			return writeSearchRecord(ctx, transaction, searchRebuildKey(), rebuildRecordFor(next))
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rebuild.switch_failed",
			"record switched index "+read.TargetIndex,
			uuid.Nil,
			err,
		)
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.rebuild.switched",
		slog.String("rebuild_id", read.ID.String()),
		slog.String("index", read.TargetIndex),
		slog.String("retiring_index", read.SourceIndex),
	)

	return nil
}
