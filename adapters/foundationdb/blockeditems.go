package foundationdb

import (
	"context"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// decodeStuckWork decodes (search_attempt, class, orgID, nodeID) and its
// count. It reports false for a count below searchFailureLimit.
func decodeStuckWork(
	ctx context.Context,
	transaction fdb.Transaction,
	entry fdb.KeyValue,
) (searchdomain.StuckWork, bool, error) {
	var none searchdomain.StuckWork
	attempts, err := unpackCounter(ctx, entry.Value)
	if err != nil || attempts < searchFailureLimit {
		return none, false, err
	}

	values, err := tuple.Unpack(stripPrefix(entry.Key))
	if err != nil {
		return none, false, searchReadFailure(ctx, "unpack search attempt key", err)
	}

	if len(values) != attemptFields {
		return none, false, searchReadFailure(
			ctx,
			"decode search attempt key",
			fmt.Errorf("%w %d values", errSearchAttemptKeyHas, len(values)),
		)
	}

	class, classOK := values[1].(string)
	orgText, orgOK := values[2].(string)
	nodeText, nodeOK := values[3].(string)
	orgID, orgErr := uuid.Parse(orgText)
	nodeID, nodeErr := uuid.Parse(nodeText)
	if !classOK || !orgOK || !nodeOK || orgErr != nil || nodeErr != nil {
		return none, false, searchReadFailure(
			ctx,
			"decode search attempt key",
			errSearchAttemptKeyIdentityIsInvalid,
		)
	}

	itemID, err := searchItemID(ctx, transaction, searchdomain.WorkClass(class), orgID, nodeID)
	if err != nil {
		return none, false, err
	}

	message, err := transaction.Get(fdb.Key(searchErrorKey(class, orgID, nodeID))).Get()
	if err != nil {
		return none, false, searchReadFailure(
			ctx,
			"read last search failure of "+class+" work "+itemID,
			err,
		)
	}

	return searchdomain.StuckWork{
		Class:     searchdomain.WorkClass(class),
		OrgID:     orgID,
		NodeID:    nodeID,
		ItemID:    itemID,
		Attempts:  attempts,
		LastError: string(message),
	}, true, nil
}

// searchItemID returns the node ID of node work, the organization ID of
// rescan or rollout work, or the ID of the index replacement for rebuild
// work. A rebuild item without a replacement record returns an empty ID.
func searchItemID(
	ctx context.Context,
	transaction fdb.Transaction,
	class searchdomain.WorkClass,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) (string, error) {
	if nodeID != uuid.Nil {
		return nodeID.String(), nil
	}

	if class != searchdomain.WorkClassRebuild {
		return orgID.String(), nil
	}

	rebuild, found, err := readRebuild(ctx, transaction)
	if err != nil || !found {
		return "", err
	}

	return rebuild.ID.String(), nil
}
