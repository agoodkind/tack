package ops

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func repairReferenceTemplate(
	ctx context.Context,
	env *Env,
	orgID uuid.UUID,
	view *node.View,
) (*node.Type, *node.ReferenceTemplate, map[string]*node.Type, error) {
	nodeTypes, err := env.Stores.NodeTypes.List(ctx, orgID)
	if err != nil {
		wrapped := fmt.Errorf("list node types for org %s: %w", orgID, err)
		env.Log.WarnContext(
			ctx,
			"repair.reference_uniqueness.types_failed",
			slog.String("org_id", orgID.String()),
			slog.String("err", wrapped.Error()),
		)

		return nil, nil, nil, wrapped
	}

	typeIndex := node.BuildTypeIndex(nodeTypes)
	nodeType := typeIndex[view.NodeType]
	if nodeType == nil {
		return nil, nil, nil, &opsError{
			message: fmt.Sprintf("node %s has unknown type %q", view.ID, view.NodeType),
		}
	}

	template := nodeType.PrimaryReferenceTemplate()
	if template == nil || template.Generated == "" {
		return nil, nil, nil, generatedPrimaryReferenceMissingError{
			NodeType: nodeType.TypeKey,
			NodeID:   view.ID,
		}
	}

	return nodeType, template, typeIndex, nil
}

type generatedPrimaryReferenceMissingError struct {
	NodeType string
	NodeID   uuid.UUID
}

func (failure generatedPrimaryReferenceMissingError) Error() string {
	return fmt.Sprintf(
		"node type %q does not define a generated primary reference for node %s",
		failure.NodeType,
		failure.NodeID,
	)
}
