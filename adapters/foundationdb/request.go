package foundationdb

import (
	"context"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// These constants identify the rescan phases. Each pass first indexes the
// organization's property definitions and node types, then reads its nodes.
const (
	scanDefinitions = "definitions"
	scanTypes       = "types"
	scanNodes       = "nodes"
)

// maxRescanNames limits each set of property names, type keys, and features
// in one content rescan. If any set exceeds the limit, the scan schedules
// content work for every node.
const maxRescanNames = 64

// searchRescanRequest selects work for one organization rescan.
// AllContent selects content work for every node. Names selects content
// work for nodes with a value under one of the property names. TypeKeys and
// Features select content work for nodes of those types with a value under
// a definition that applies to one of those features. Access selects access
// work for every node. Projection requests digest recomputation during the
// metadata pass and activation of this writer's renderer and format.
type searchRescanRequest struct {
	AllContent bool
	Names      []string
	TypeKeys   []string
	Features   []string
	Access     bool
	Projection bool
}

// searchProjectionTarget records the projection recomputation for one
// metadata pass. Sum stores the hex sum of contributions the pass has read.
// Epoch records the organization's metadata epoch when the pass started.
type searchProjectionTarget struct {
	Renderer int    `json:"renderer"`
	Format   int    `json:"format"`
	Sum      string `json:"sum"`
	Epoch    int64  `json:"epoch"`
}

// requestSearchRescan records a rescan of every node in orgID inside the
// caller's transaction. The rescan processes bounded pages. A request
// without projection recomputation keeps the scan cursor. During the node
// pass, it records the cursor as Stop. After reading the last node, the
// pass restarts at the first node and ends at Stop. A projection request
// restarts the metadata pass. The following node pass starts at Stop.
// The scan reads every node after the latest request.
func requestSearchRescan(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	orgID uuid.UUID,
	request searchRescanRequest,
) error {
	generation, err := incrementSearchCounter(ctx, transaction, searchScanKey(orgID))
	if err != nil {
		return err
	}

	class := searchdomain.WorkClassRescan
	existing, found, err := readSearchWork(ctx, transaction, class, orgID, uuid.Nil)
	if err != nil {
		return err
	}

	state := searchScanRecord{
		Phase:      scanDefinitions,
		Cursor:     "",
		Stop:       "",
		Wrapped:    false,
		Content:    false,
		Names:      nil,
		TypeKeys:   nil,
		Features:   nil,
		Access:     false,
		Projection: nil,
	}
	var previous *searchWorkRecord
	if found {
		previous = &existing
		stored, stateFound, readErr := readScanState(ctx, transaction, orgID)
		if readErr != nil {
			return readErr
		}

		if stateFound {
			state = stored
			if state.Phase == scanNodes {
				state.Stop = state.Cursor
				state.Wrapped = false
			}
		}
	}

	state = mergeScanRequest(state, request)
	if request.Projection {
		epoch, epochErr := readSearchCounter(ctx, transaction, searchEpochKey(orgID))
		if epochErr != nil {
			return epochErr
		}

		state = restartProjectionPass(state, epoch)
	}

	if err := writeSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(class), orgID, uuid.Nil),
		state,
	); err != nil {
		return err
	}

	record := searchWorkRecord{
		OrgID:      orgID,
		NodeID:     uuid.Nil,
		Generation: generation,
		Revision:   0,
		Deleted:    false,
		EnqueuedAt: now.UTC(),
	}

	return writeSearchWork(ctx, transaction, class, record, previous)
}
