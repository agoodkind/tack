package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// promotePropertyWarnings replaces the node's verified warnings with the
// staged warnings for the claimed work class after indexing completes. It
// preserves the verified set if the staged revision or projection differs,
// or if the verified revision is newer. It then clears the staged set.
func promotePropertyWarnings(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	revision int64,
	projection string,
) error {
	class := string(work.Class)
	encoded, err := transaction.Get(
		fdb.Key(stagedWarningVersionKey(class, work.OrgID, work.NodeID)),
	).Get()
	if err != nil {
		return searchReadFailure(ctx, "read staged warning version", err)
	}

	if len(encoded) == 0 {
		return nil
	}

	var staged stagedWarningVersion
	if err := json.Unmarshal(encoded, &staged); err != nil {
		return searchReadFailure(
			ctx,
			"decode staged warning version of node "+work.NodeID.String(),
			err,
		)
	}

	if staged.Revision != revision || staged.Projection != projection {
		return nil
	}

	verified, err := readSearchCounter(
		ctx,
		transaction,
		searchWarningRevisionKey(work.OrgID, work.NodeID),
	)
	if err != nil {
		return err
	}

	if verified <= revision {
		if err := replaceVerifiedWarnings(ctx, transaction, work, revision); err != nil {
			return err
		}
	}

	transaction.Clear(fdb.Key(stagedWarningVersionKey(class, work.OrgID, work.NodeID)))

	return clearPrefixRange(ctx, transaction, stagedWarningPrefix(class, work.OrgID, work.NodeID))
}

// replaceVerifiedWarnings copies the staged warnings for the claimed work
// class into the verified set and records revision as the verified revision.
func replaceVerifiedWarnings(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	revision int64,
) error {
	stagedRange, err := fdb.PrefixRange(
		stagedWarningPrefix(string(work.Class), work.OrgID, work.NodeID),
	)
	if err != nil {
		return searchReadFailure(ctx, "create staged warning range", err)
	}

	items, err := transaction.GetRange(stagedRange, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		return searchReadFailure(ctx, "read staged warnings", err)
	}

	if err := clearPrefixRange(
		ctx,
		transaction,
		searchWarningPrefix(work.OrgID, work.NodeID),
	); err != nil {
		return err
	}

	for _, item := range items {
		var diagnostic node.PropertyDiagnostic
		if err := json.Unmarshal(item.Value, &diagnostic); err != nil {
			return searchReadFailure(
				ctx,
				"decode staged warning of node "+work.NodeID.String(),
				err,
			)
		}

		transaction.Set(
			fdb.Key(searchWarningKey(work.OrgID, work.NodeID, diagnostic.PropertyName)),
			item.Value,
		)
	}

	writeSearchCounter(transaction, searchWarningRevisionKey(work.OrgID, work.NodeID), revision)

	return nil
}

// clearPropertyWarnings removes all verified and staged warning keys for a
// deleted node.
func clearPropertyWarnings(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
) error {
	if err := clearPrefixRange(ctx, transaction, searchWarningPrefix(orgID, nodeID)); err != nil {
		return err
	}

	transaction.Clear(fdb.Key(searchWarningRevisionKey(orgID, nodeID)))

	for _, class := range searchNodeClasses {
		transaction.Clear(fdb.Key(stagedWarningVersionKey(string(class), orgID, nodeID)))
		if err := clearPrefixRange(
			ctx,
			transaction,
			stagedWarningPrefix(string(class), orgID, nodeID),
		); err != nil {
			return err
		}
	}

	return nil
}

func clearPrefixRange(ctx context.Context, transaction fdb.Transaction, prefix []byte) error {
	keyRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		return searchReadFailure(ctx, "create warning range", err)
	}

	transaction.ClearRange(keyRange)

	return nil
}
