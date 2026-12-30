package foundationdb

import (
	"context"
	"slices"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// currentRebuildDocument decodes one issued key and reports whether its
// revision is the node's current revision. versions caches the write
// versions of each authority within one batch.
func currentRebuildDocument(
	ctx context.Context,
	transaction fdb.Transaction,
	item fdb.KeyValue,
	versions map[uuid.UUID][]string,
) (searchdomain.RebuildDocument, bool, error) {
	var none searchdomain.RebuildDocument
	document, err := decodeIssuedDocument(ctx, item)
	if err != nil {
		return none, false, err
	}

	values, err := tuple.Unpack(stripPrefix(item.Key))
	if err != nil {
		return none, false, searchReadFailure(ctx, "unpack issued key", err)
	}

	orgText, orgOK := values[1].(string)
	nodeText, nodeOK := values[2].(string)
	orgID, orgErr := uuid.Parse(orgText)
	nodeID, nodeErr := uuid.Parse(nodeText)
	if !orgOK || !nodeOK || orgErr != nil || nodeErr != nil {
		return none, false, searchReadFailure(
			ctx,
			"decode issued key",
			errIssuedKeyIdentityIsInvalid,
		)
	}

	revision, err := readSearchCounter(ctx, transaction, searchRevisionKey(orgID, nodeID))
	if err != nil || revision != document.Revision {
		return none, false, err
	}

	required, cached := versions[orgID]
	if !cached {
		rollout, rolloutErr := readRollout(ctx, transaction, orgID)
		if rolloutErr != nil {
			return none, false, rolloutErr
		}

		required = slices.Sorted(slices.Values(rollout.WriteVersions))
		versions[orgID] = required
	}

	return searchdomain.RebuildDocument{
		OrgID:    orgID,
		NodeID:   nodeID,
		Document: document,
		Versions: required,
	}, true, nil
}
