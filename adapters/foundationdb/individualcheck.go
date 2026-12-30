package foundationdb

import (
	"context"
	"encoding/base64"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// checkAffectedNode reads a node's pending work and recorded access
// generation, then checks for an issued page after its last page in the
// batch. It marks the node covered when that read does not find another
// page. A node with pending live, access, cleanup, or copy work waits. After
// that work finishes, it reads the node resolution and marks a node that no
// longer resolves covered. For a node that still resolves, it checks each
// page in the batch for access or content repair.
func checkAffectedNode(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	record *searchRolloutRecord,
	nodeID uuid.UUID,
	documents []searchdomain.RolloutDocument,
	states map[string]searchdomain.DocumentAccess,
	cursor string,
) (affectedCheck, error) {
	check := affectedCheck{repair: 0, covered: false, cursor: cursor}
	nodeState, err := readRolloutNodeState(ctx, transaction, work.OrgID, nodeID)
	if err != nil {
		return check, err
	}

	if len(documents) > 0 {
		last := documents[len(documents)-1]
		check.cursor = base64.RawURLEncoding.EncodeToString(
			searchIssuedKey(
				work.OrgID,
				nodeID,
				last.Document.Revision,
				last.Document.Ordinal,
				last.Document.Projection,
			),
		)
	}

	keyRange, begin, err := affectedPageRange(ctx, work.OrgID, nodeID, check.cursor)
	if err != nil {
		return check, err
	}

	more, err := transaction.GetRange(
		fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)},
		fdb.RangeOptions{Limit: 1},
	).GetSliceWithError()
	if err != nil {
		return check, searchReadFailure(
			ctx,
			"read issued documents of affected node "+nodeID.String(),
			err,
		)
	}

	check.covered = len(more) == 0
	if nodeState.pending {
		check.repair = rolloutRepairWait

		return check, nil
	}

	resolved, err := transaction.Get(fdb.Key(nodeResolveKey(nodeID))).Get()
	if err != nil {
		return check, searchReadFailure(
			ctx,
			"read node resolution of affected node "+nodeID.String(),
			err,
		)
	}

	if len(resolved) == 0 {
		check.covered = true

		return check, nil
	}

	for _, document := range documents {
		if repair := pageRepair(
			states[document.Document.DocumentID],
			record.WriteVersions,
			nodeState,
		); repair > check.repair {
			check.repair = repair
		}
	}

	return check, nil
}
