package foundationdb

import (
	"context"
	"encoding/hex"
	"slices"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// restartProjectionPass restarts state's metadata pass with a zero sum
// for this writer's renderer and format.
func restartProjectionPass(state searchScanRecord, epoch int64) searchScanRecord {
	state.Phase, state.Cursor = scanDefinitions, ""
	state.Projection = &searchProjectionTarget{
		Renderer: node.SearchRendererVersion,
		Format:   searchProjectionFormat,
		Sum:      hex.EncodeToString(sumContributions(nil, nil, nil)),
		Epoch:    epoch,
	}

	return state
}

// allContent reports whether state schedules content work for every node.
func allContent(state searchScanRecord) bool {
	return state.Content && len(state.Names) == 0 && len(state.TypeKeys) == 0
}

// mergeScanRequest adds one request's content selection and access flag to
// the scan state. A request for all content clears Names, TypeKeys, and
// Features. If any selection set exceeds maxRescanNames, it selects content
// work for every node.
func mergeScanRequest(state searchScanRecord, request searchRescanRequest) searchScanRecord {
	state.Access = state.Access || request.Access
	selective := len(request.Names) > 0 || len(request.TypeKeys) > 0 && len(request.Features) > 0
	switch {
	case request.AllContent || allContent(state):
		return selectAllContent(state)
	case !selective:
		return state
	}

	state.Content = true
	state.Names = mergeNames(state.Names, request.Names)
	if len(request.Features) > 0 {
		state.TypeKeys = mergeNames(state.TypeKeys, request.TypeKeys)
		state.Features = mergeNames(state.Features, request.Features)
	}

	if len(state.Names) > maxRescanNames || len(state.TypeKeys) > maxRescanNames ||
		len(state.Features) > maxRescanNames {
		return selectAllContent(state)
	}

	return state
}

func selectAllContent(state searchScanRecord) searchScanRecord {
	state.Content = true
	state.Names, state.TypeKeys, state.Features = nil, nil, nil

	return state
}

// mergeNames returns the sorted distinct values from current and added.
func mergeNames(current, added []string) []string {
	merged := slices.Clone(current)

	for _, name := range added {
		if name != "" && !slices.Contains(merged, name) {
			merged = append(merged, name)
		}
	}

	slices.Sort(merged)

	return merged
}

// rescanProgress maps the scan state to the claim's phase and cursor. The
// metadata phases report PhaseMetadata. The node pass reports PhasePages.
func rescanProgress(
	ctx context.Context,
	tr fdb.Transaction,
	record searchWorkRecord,
	initial searchProgressRecord,
) (searchProgressRecord, error) {
	state, found, err := readScanState(ctx, tr, record.OrgID)
	if err != nil || !found {
		return initial, err
	}

	initial.Cursor = state.Cursor
	if state.Phase != scanNodes {
		initial.Phase = string(searchdomain.PhaseMetadata)
	}

	return initial, nil
}

func readScanState(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
) (searchScanRecord, bool, error) {
	var state searchScanRecord
	found, err := readSearchRecord(
		ctx,
		transaction,
		searchCursorKey(string(searchdomain.WorkClassRescan), orgID, uuid.Nil),
		&state,
	)

	return state, found, err
}
