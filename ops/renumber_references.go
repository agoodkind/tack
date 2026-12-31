package ops

import (
	"context"
	"fmt"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func renumberDuplicateGroup(
	ctx context.Context,
	env *Env,
	duplicate DuplicateReference,
	opts RepairReferenceOptions,
	beforeRename func() error,
) ([]ReferenceRename, error) {
	ordered := append([]uuid.UUID(nil), duplicate.NodeIDs...)
	sort.Slice(
		ordered,
		func(i, j int) bool {
			return ordered[i].String() < ordered[j].String()
		},
	)
	// UUIDv7 ascending order lists the oldest node first. Select the retained
	// node by index; rotating three or more nodes would retain the second-oldest
	// instead of the newest.
	retainIndex := 0
	if opts.Keep == keepNewest {
		retainIndex = len(ordered) - 1
	}

	return renumberGroupNodes(
		ordered,
		retainIndex,
		func(nodeID uuid.UUID) (ReferenceRename, error) {
			if beforeRename != nil {
				if err := beforeRename(); err != nil {
					return ReferenceRename{}, err
				}
			}

			return renumberOneNode(ctx, env, duplicate, nodeID, opts.Execute)
		},
	)
}

// renumberGroupNodes renames every node in the group except the one at
// retainIndex, and returns the renames it applied even when one fails.
//
// Each rename commits in a separate FoundationDB transaction. Return earlier
// renames on failure for audit recording. A rerun cannot recover that evidence
// because renamed nodes no longer appear in the duplicate plan (TACK-452).
func renumberGroupNodes(
	ordered []uuid.UUID,
	retainIndex int,
	renameOne func(uuid.UUID) (ReferenceRename, error),
) ([]ReferenceRename, error) {
	renamed := make([]ReferenceRename, 0, len(ordered))
	for index, nodeID := range ordered {
		if index == retainIndex {
			continue
		}

		rename, err := renameOne(nodeID)
		if err != nil {
			return renamed, err
		}

		renamed = append(renamed, rename)
	}

	return renamed, nil
}

func renumberOneNode(
	ctx context.Context,
	env *Env,
	duplicate DuplicateReference,
	nodeID uuid.UUID,
	execute bool,
) (ReferenceRename, error) {
	updated, readDigest, err := env.Stores.Nodes.GetForUpdate(ctx, duplicate.OrgID, nodeID)
	if err != nil {
		wrapped := fmt.Errorf("read node %s for renumber: %w", nodeID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.node_get_failed",
			slog.String("node_id", nodeID.String()),
			slog.String("err", wrapped.Error()),
		)

		return ReferenceRename{}, wrapped
	}

	if updated == nil {
		return ReferenceRename{}, &opsError{
			message: fmt.Sprintf("read node %s for renumber: not found", nodeID),
		}
	}

	view := viewFromRepairedNode(updated)
	nodeType, template, typeIndex, typeErr := repairReferenceTemplate(
		ctx,
		env,
		duplicate.OrgID,
		view,
	)
	if typeErr != nil {
		return ReferenceRename{}, typeErr
	}

	scopeRefs, err := scopeReferencesForView(
		ctx,
		env,
		duplicate.OrgID,
		typeIndex,
		view,
		map[uuid.UUID]map[string]string{},
	)
	if err != nil {
		return ReferenceRename{}, err
	}

	counterKey, err := template.CounterKey(node.ReferenceRenderInput{
		NodeTypeKey: nodeType.TypeKey,
		Props:       view.Props,
		ScopeRefs:   scopeRefs,
	})
	if err != nil {
		wrapped := fmt.Errorf("derive counter key for node %s: %w", nodeID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.counter_key_failed",
			slog.String("node_id", nodeID.String()),
			slog.String("err", wrapped.Error()),
		)

		return ReferenceRename{}, wrapped
	}

	if !execute {
		return ReferenceRename{
			OrgID:  duplicate.OrgID,
			NodeID: nodeID,
			From:   duplicate.Encoded,
			To:     "(next value on " + counterKey + ")",
		}, nil
	}

	return writeReplacementReference(
		ctx,
		env,
		duplicate,
		nodeID,
		updated,
		readDigest,
		nodeType,
		template,
		scopeRefs,
		counterKey,
	)
}
