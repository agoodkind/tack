package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// scheduleDeletedFanout records each counterpart of a deleted node with one
// blind write and puts one access work item of the deleted node in the
// dependents phase. The work item schedules access work for the recorded
// counterparts in bounded slices. A delete without counterparts records no
// access work.
func scheduleDeletedFanout(
	ctx context.Context,
	transaction fdb.Transaction,
	deletion searchWorkRecord,
	counterparts []uuid.UUID,
) error {
	recorded := 0

	for _, counterpartID := range counterparts {
		if counterpartID == deletion.NodeID || counterpartID == uuid.Nil {
			continue
		}

		transaction.Set(
			fdb.Key(searchFanoutKey(deletion.OrgID, deletion.NodeID, counterpartID)),
			[]byte{},
		)
		recorded++
	}

	if recorded == 0 {
		return nil
	}

	addPermissionEvent(transaction, deletion.OrgID)
	class := searchdomain.WorkClassAccess
	if err := writeSearchWork(ctx, transaction, class, deletion, nil); err != nil {
		return err
	}

	if err := recordRolloutAffected(ctx, transaction, deletion.OrgID, deletion.NodeID); err != nil {
		return err
	}

	return writeSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(class), deletion.OrgID, deletion.NodeID),
		searchProgressRecord{
			Revision:   deletion.Revision,
			Generation: deletion.Generation,
			Projection: "",
			Cursor:     "",
			Ordinal:    0,
			Phase:      string(searchdomain.PhaseDependents),
		},
	)
}

// readDeletedFanout reads at most limit recorded counterparts of a deleted
// node, starting at the first recorded counterpart. ScheduleDependents
// clears each counterpart it schedules.
func (s *SearchAccessStateStore) readDeletedFanout(
	ctx context.Context,
	work searchdomain.Work,
	limit int,
) (node.IDPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_access.deleted_fanout")(&operationErr)
	page, operationErr := s.readDeletedFanoutTransaction(ctx, work, limit)

	return page, operationErr
}

func (s *SearchAccessStateStore) readDeletedFanoutTransaction(
	ctx context.Context,
	work searchdomain.Work,
	limit int,
) (node.IDPage, error) {
	var page node.IDPage
	keyRange, err := fdb.PrefixRange(searchFanoutPrefix(work.OrgID, work.NodeID))
	if err != nil {
		return page, searchStorageError(
			ctx,
			"search.fanout.range_failed",
			"create deleted fanout range",
			work.NodeID,
			err,
		)
	}

	var items []fdb.KeyValue
	err = transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			items, readErr = tr.GetRange(
				keyRange,
				fdb.RangeOptions{Limit: limit + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read deleted fanout", readErr)
			}

			return nil
		},
	)
	if err != nil {
		return page, searchStorageError(
			ctx,
			"search.fanout.read_failed",
			"read deleted fanout",
			work.NodeID,
			err,
		)
	}

	page = node.IDPage{
		IDs:        make([]uuid.UUID, 0, min(len(items), limit)),
		NextCursor: "",
		Done:       len(items) <= limit,
	}
	for index, item := range items {
		if index == limit {
			break
		}

		counterpartID, decodeErr := lastTupleID(ctx, item.Key)
		if decodeErr != nil {
			return node.IDPage{}, searchStorageError(
				ctx,
				"search.fanout.decode_failed",
				"decode deleted fanout",
				work.NodeID,
				decodeErr,
			)
		}

		page.IDs = append(page.IDs, counterpartID)
	}

	return page, nil
}
