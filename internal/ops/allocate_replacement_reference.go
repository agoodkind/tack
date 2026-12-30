package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strconv"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func writeReplacementReference(
	ctx context.Context,
	env *Env,
	duplicate DuplicateReference,
	nodeID uuid.UUID,
	updated *node.Node,
	readDigest node.Digest,
	nodeType *node.Type,
	template *node.ReferenceTemplate,
	scopeRefs map[string]string,
	counterKey string,
) (ReferenceRename, error) {
	nextValue, err := env.Stores.Nodes.AllocateSequenceByKey(ctx, duplicate.OrgID, counterKey)
	if err != nil {
		wrapped := fmt.Errorf("allocate replacement value for node %s: %w", nodeID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.allocate_failed",
			slog.String("node_id", nodeID.String()),
			slog.String("err", wrapped.Error()),
		)

		return ReferenceRename{}, wrapped
	}

	oldProps := maps.Clone(updated.Props)
	updated.Props[template.Generated] = json.RawMessage(strconv.FormatInt(nextValue, 10))
	rendered, err := template.Render(node.ReferenceRenderInput{
		NodeTypeKey: nodeType.TypeKey,
		Props:       updated.Props,
		ScopeRefs:   scopeRefs,
	})
	if err != nil {
		wrapped := fmt.Errorf("render replacement reference for node %s: %w", nodeID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.render_failed",
			slog.String("node_id", nodeID.String()),
			slog.String("err", wrapped.Error()),
		)

		return ReferenceRename{}, wrapped
	}

	propertyDefs, err := env.Stores.PropertyDefs.List(ctx, duplicate.OrgID)
	if err != nil {
		wrapped := fmt.Errorf("list property definitions for org %s: %w", duplicate.OrgID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.property_defs_failed",
			slog.String("org_id", duplicate.OrgID.String()),
			slog.String("err", wrapped.Error()),
		)

		return ReferenceRename{}, wrapped
	}

	updatedView := viewFromRepairedNode(updated)
	referenceKeys := []node.ReferenceKey{{TemplateName: template.Name, Encoded: rendered}}
	if err := env.Stores.Nodes.UpdateAtomicFrom(
		ctx,
		readDigest,
		updated,
		updatedView,
		oldProps,
		indexedPropsFor(nodeType, propertyDefs),
		referenceKeys,
	); err != nil {
		wrapped := fmt.Errorf("write renumbered node %s: %w", nodeID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.update_failed",
			slog.String("node_id", nodeID.String()),
			slog.String("err", wrapped.Error()),
		)

		return ReferenceRename{}, wrapped
	}

	return ReferenceRename{
		OrgID:  duplicate.OrgID,
		NodeID: nodeID,
		From:   duplicate.Encoded,
		To:     rendered,
	}, nil
}
