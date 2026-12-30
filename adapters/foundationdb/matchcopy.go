package foundationdb

import (
	"context"
	"slices"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompleteRebuildVerify checks one verified batch.
//
// A node that already has pending work receives no repair. For every other
// node, a page missing from the target schedules a copy of the node, and a
// page with other write versions schedules access work that updates every
// page of the node. The verification then waits at the same cursor. A clean
// last batch starts the switch. It reports whether the replacement waits.
//
//   - Verification can schedule a repair.
func (s *SearchRebuildStore) CompleteRebuildVerify(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
	batch searchdomain.RebuildBatch,
	states map[string]searchdomain.DocumentAccess,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.complete_verify")(&operationErr)
	waiting, operationErr := s.completeRebuildVerify(ctx, work, read, batch, states)

	return waiting, operationErr
}

// rebuildRepair is one node the target lacks or stores with other versions.
type rebuildRepair struct {
	orgID   uuid.UUID
	missing bool
}

func mismatchedRebuildNodes(
	documents []searchdomain.RebuildDocument,
	states map[string]searchdomain.DocumentAccess,
) map[uuid.UUID]rebuildRepair {
	mismatched := make(map[uuid.UUID]rebuildRepair)

	for _, document := range documents {
		state := states[document.Document.DocumentID]
		stored := slices.Sorted(slices.Values(state.Versions))
		if state.Found && !state.Retired && slices.Equal(stored, document.Versions) {
			continue
		}

		missing := !state.Found || state.Retired || mismatched[document.NodeID].missing
		mismatched[document.NodeID] = rebuildRepair{orgID: document.OrgID, missing: missing}
	}

	return mismatched
}

func scheduleRebuildRepairs(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	mismatched map[uuid.UUID]rebuildRepair,
) error {
	for nodeID, repair := range mismatched {
		pending := false

		for _, class := range searchNodeClasses {
			_, found, err := readSearchWork(ctx, transaction, class, repair.orgID, nodeID)
			if err != nil {
				return err
			}

			pending = pending || found
		}

		if pending {
			continue
		}

		if repair.missing {
			if err := scheduleCopy(ctx, transaction, now, repair.orgID, nodeID); err != nil {
				return err
			}

			continue
		}

		if err := scheduleAccessRepair(ctx, transaction, now, repair.orgID, nodeID); err != nil {
			return err
		}
	}

	return nil
}

func (s *SearchRebuildStore) completeRebuildVerify(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
	batch searchdomain.RebuildBatch,
	states map[string]searchdomain.DocumentAccess,
) (bool, error) {
	var waiting bool
	err := s.rebuildStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, _ searchWorkRecord) error {
			if read.State != searchdomain.RebuildVerifying {
				return searchdomain.ErrWorkChanged
			}

			mismatched := mismatchedRebuildNodes(batch.Documents, states)
			if len(mismatched) > 0 {
				waiting = true

				return scheduleRebuildRepairs(
					ctx,
					transaction,
					s.work.clock.Now().UTC(),
					mismatched,
				)
			}

			next := read
			next.VerifyCursor = batch.NextCursor
			if batch.Done {
				next.State, next.VerifyCursor = searchdomain.RebuildSwitching, ""
			}

			return writeSearchRecord(ctx, transaction, searchRebuildKey(), rebuildRecordFor(next))
		},
	)
	if err != nil {
		return false, searchStorageError(
			ctx,
			"search.rebuild.verify_failed",
			"checkpoint replacement verification",
			uuid.Nil,
			err,
		)
	}

	return waiting, nil
}
