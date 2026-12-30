package foundationdb

import (
	"context"
	"slices"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
)

// writeAccessProgress stores the phase and cursor of access work.
func writeAccessProgress(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	record searchWorkRecord,
) error {
	return writeSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(work.Class), work.OrgID, work.NodeID),
		searchProgressRecord{
			Revision:   record.Revision,
			Generation: record.Generation,
			Projection: "",
			Cursor:     work.Cursor,
			Ordinal:    0,
			Phase:      string(work.Phase),
		},
	)
}

// sameAccess compares write versions and keys and ignores the generation.
// The generation orders writes and identifies no access decision.
func sameAccess(recorded, compiled node.SearchAccess) bool {
	return slices.Equal(recorded.Versions, compiled.Versions) &&
		slices.Equal(recorded.Keys, compiled.Keys)
}

// accessRecordFor returns the recorded access state of one node. For a node
// without a record, it returns the stable policy version with no keys.
func accessRecordFor(
	ctx context.Context,
	tr fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (searchAccessRecord, error) {
	var record searchAccessRecord
	found, err := readSearchRecord(ctx, tr, searchAccessKey(orgID, nodeID), &record)
	if err != nil || found {
		return record, err
	}

	return searchAccessRecord{
		Access: node.SearchAccess{
			Versions:   []string{searchaccess.StableVersion},
			Keys:       []string{},
			Generation: 0,
		},
		PagesPending:      false,
		DependentsPending: false,
		PageAccess:        nil,
		PageAccessTracked: false,
	}, nil
}

// scheduleAccessRepair marks the node's existing access record as having
// pending pages and schedules access work at a new generation. That access
// work rewrites every page of the node. A plain access schedule updates no
// page when the recorded access already equals the compiled access.
func scheduleAccessRepair(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) error {
	var state searchAccessRecord
	found, err := readSearchRecord(ctx, transaction, searchAccessKey(orgID, nodeID), &state)
	if err != nil {
		return err
	}

	if found {
		state.PagesPending = true
		if err := writeSearchRecord(
			ctx,
			transaction,
			searchAccessKey(orgID, nodeID),
			state,
		); err != nil {
			return err
		}
	}

	return scheduleExistingSearchChange(ctx, transaction, now, orgID, nodeID, searchChangeAccess)
}

// accessStateFor returns the recorded write versions and keys of one node.
func accessStateFor(
	ctx context.Context,
	tr fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (node.SearchAccess, error) {
	record, err := accessRecordFor(ctx, tr, orgID, nodeID)

	return record.Access, err
}
