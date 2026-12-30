package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompleteRescan schedules the requested work for one bounded batch of
// scanned nodes in one transaction and checkpoints the scan.
//
// A pass with a Stop cursor restarts at the first node after the last node,
// and the restarted pass ends once it has read Stop.
//
//   - A page of 3 nodes can schedule 3 updates.
func (s *SearchWorkStore) CompleteRescan(
	ctx context.Context,
	work searchdomain.Work,
	scan searchdomain.ScanResult,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.complete_rescan")(&operationErr)
	operationErr = s.completeRescan(ctx, work, scan)

	return operationErr
}

func (s *SearchWorkStore) completeRescan(
	ctx context.Context,
	work searchdomain.Work,
	scan searchdomain.ScanResult,
) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			record, err := s.verifyClaim(ctx, transaction, work)
			if err != nil {
				return err
			}

			state, found, err := readScanState(ctx, transaction, work.OrgID)
			if err != nil || !found || state.Phase != scanNodes || state.Cursor != work.Cursor {
				return claimMismatch(err)
			}

			now := s.clock.Now()
			affected, err := nodesWithNames(ctx, transaction, scan.Nodes, state)
			if err != nil {
				return err
			}

			for _, nodeID := range scan.Nodes {
				if err := scheduleRescannedNode(
					ctx,
					transaction,
					now,
					work.OrgID,
					nodeID,
					state,
					affected[nodeID],
				); err != nil {
					return err
				}
			}

			finished, err := advanceScan(ctx, &state, scan)
			if err != nil {
				return err
			}

			if finished {
				clearSearchWork(transaction, work, record)

				return nil
			}

			return writeSearchRecord(
				ctx,
				transaction,
				searchCursorKey(string(work.Class), work.OrgID, uuid.Nil),
				state,
			)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rescan.checkpoint_failed",
			"checkpoint search rescan of organization "+work.OrgID.String(),
			work.NodeID,
			err,
		)
	}

	return nil
}
