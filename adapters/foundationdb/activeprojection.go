package foundationdb

import (
	"context"
	"encoding/hex"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// requireActiveProjection returns [node.ErrContentChanged] unless projection
// is the identity of the organization's active projection.
func requireActiveProjection(
	ctx context.Context,
	tr fdb.Transaction,
	orgID uuid.UUID,
	projection string,
) error {
	active, err := projectionVersion(ctx, tr, orgID)
	if err != nil {
		return err
	}

	if active != projection {
		return node.ErrContentChanged
	}

	return nil
}

// projectionChange records the changes that one metadata write makes to
// the projection digests. previous and next store the format contributions.
// legacyPrevious and legacyNext store the legacy declaration hashes.
// created reports whether the record did not exist before the write.
type projectionChange struct {
	previous       []byte
	next           []byte
	legacyPrevious []byte
	legacyNext     []byte
	created        bool
}

// applyProjectionChange updates the organization's projection for one
// metadata write. It updates the digest when the state uses this writer's
// renderer and format. It clears a state with another renderer or format.
// The next activation recomputes that digest. If the state does not exist,
// it updates the legacy digest. The first metadata record also creates
// the state for this writer.
func applyProjectionChange(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	change projectionChange,
) error {
	state, found, err := readProjectionState(ctx, transaction, orgID)
	if err != nil {
		return err
	}

	switch {
	case found && state.writerProjection():
		state.Digest, err = replaceContribution(ctx, state.Digest, change.previous, change.next)
		if err != nil {
			return err
		}

		return writeSearchRecord(ctx, transaction, searchProjectionStateKey(orgID), state)
	case found:
		transaction.Clear(fdb.Key(searchProjectionStateKey(orgID)))

		return nil
	}

	if err := updateProjectionDigest(
		ctx,
		transaction,
		orgID,
		change.legacyPrevious,
		change.legacyNext,
	); err != nil {
		return err
	}

	if !change.created {
		return nil
	}

	empty, err := organizationHasNoMetadata(ctx, transaction, orgID)
	if err != nil || !empty {
		return err
	}

	return writeSearchRecord(
		ctx,
		transaction,
		searchProjectionStateKey(orgID),
		searchProjectionState{
			Renderer:   node.SearchRendererVersion,
			Format:     searchProjectionFormat,
			Digest:     hex.EncodeToString(sumContributions(nil, nil, change.next)),
			Activation: 0,
		},
	)
}

// organizationHasNoMetadata reports whether the organization does not store
// a property definition or a node type. It reads at most one key from each
// key family.
func organizationHasNoMetadata(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
) (bool, error) {
	for _, prefix := range [][]byte{propertyDefPrefix(orgID), nodeTypeDefPrefix(orgID)} {
		keyRange, err := fdb.PrefixRange(prefix)
		if err != nil {
			return false, searchReadFailure(ctx, "create metadata range", err)
		}

		items, err := transaction.GetRange(keyRange, fdb.RangeOptions{Limit: 1}).GetSliceWithError()
		if err != nil {
			return false, searchReadFailure(
				ctx,
				"read metadata of organization "+orgID.String(),
				err,
			)
		}

		if len(items) > 0 {
			return false, nil
		}
	}

	return true, nil
}
