package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

// Preview plans one repair without mutating storage.
//
// The preview includes a confirmation token for the proposed changes.
//
//	RepairPreviewInput{Class: "reference_property"}
func (c *RepairConsole) Preview(
	ctx context.Context,
	input RepairPreviewInput,
) (*RepairPreview, error) {
	if input.NodeID == uuid.Nil {
		failure := fmt.Errorf("repair preview node_id required: %w", domain.ErrInvalidArgument)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return nil, failure
	}

	plan, err := c.plan(ctx, input.Class, input.NodeID, input.Profile)
	if err != nil {
		return nil, err
	}

	return plan.preview, nil
}

// Apply re-plans the repair and writes only when the token still matches.
//
// The caller must supply the token from the preview for the selected node.
//
//	RepairApplyInput{Class: "reference_property"}
func (c *RepairConsole) Apply(
	ctx context.Context,
	input RepairApplyInput,
) (*RepairApplyResult, error) {
	if input.ActorID == uuid.Nil {
		failure := fmt.Errorf("repair apply actor_id required: %w", domain.ErrInvalidArgument)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return nil, failure
	}

	if strings.TrimSpace(input.ConfirmationToken) == "" {
		failure := fmt.Errorf(
			"repair apply confirmation token required: %w",
			domain.ErrInvalidArgument,
		)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return nil, failure
	}

	plan, err := c.plan(ctx, input.Class, input.NodeID, input.Profile)
	if err != nil {
		return nil, err
	}

	if !plan.preview.CanApply {
		failure := fmt.Errorf(
			"repair %s for node %s is not applicable: %w",
			input.Class,
			input.NodeID,
			domain.ErrFailedPrecondition,
		)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return nil, failure
	}

	if input.ConfirmationToken != plan.preview.ConfirmationToken {
		failure := fmt.Errorf(
			"repair %s confirmation token mismatch for node %s: %w",
			input.Class,
			input.NodeID,
			domain.ErrFailedPrecondition,
		)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return nil, failure
	}

	view, err := c.updater.Update(
		ctx,
		service.UpdateInput{
			NodeID:              input.NodeID,
			Props:               plan.props,
			RelationshipChanges: plan.relationshipChanges,
			ActorID:             input.ActorID,

			Name:    nil,
			ScopeID: uuid.UUID{},
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "repair.update_failed", slog.Any("err", err))

		return nil, fmt.Errorf("apply repair to node %s: %w", input.NodeID, err)
	}

	return &RepairApplyResult{Applied: true, Preview: plan.preview, View: view}, nil
}

type repairPlan struct {
	preview             *RepairPreview
	props               map[string]json.RawMessage
	relationshipChanges node.RelationshipChanges
}

func (c *RepairConsole) plan(
	ctx context.Context,
	class RepairClass,
	nodeID uuid.UUID,
	profile *RepairReferenceProfile,
) (*repairPlan, error) {
	switch class {
	case RepairClassReferenceProperty:
		return c.planReferenceProperty(ctx, nodeID, profile)
	case RepairClassParentReference:
		return c.planParentReference(ctx, nodeID, profile)
	case RepairClassPropsTransform:
		return c.planPropsTransform(ctx, nodeID, profile)
	default:
		failure := fmt.Errorf("repair class %q: %w", class, domain.ErrInvalidArgument)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return nil, failure
	}
}
