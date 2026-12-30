package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// correctNodeType counts the outcome for one stored node type. It applies
// the correction unless dryRun is true.
func correctNodeType(
	ctx context.Context,
	store FixedNodeTypeStore,
	stage FixedNodeTypeAudit,
	stored *node.Type,
	seed *node.Type,
	dryRun bool,
	result *FixedNodeTypeResult,
) error {
	result.Scanned++
	plan := planNodeTypeCorrection(stored, seed)
	if plan.Conflict != "" {
		result.Conflicted++
		result.ConflictedIDs = append(result.ConflictedIDs, stored.ID)
		change := nodeTypeChange(FixedOutcomeConflicted, stored, plan.Proposed)
		change.Reason = plan.Conflict
		result.Changes = append(result.Changes, change)
		telemetry.L(ctx).InfoContext(
			ctx,
			"metadata.fixed_node_type.conflicted",
			slog.String("org_id", stored.OrgID.String()),
			slog.String("node_type_id", stored.ID.String()),
			slog.String("type_key", stored.TypeKey),
			slog.String("reason", plan.Conflict),
		)

		return nil
	}

	corrected := plan.Corrected
	if corrected == nil {
		result.Unchanged++

		return nil
	}

	if dryRun {
		result.Corrected++
		result.CorrectedIDs = append(result.CorrectedIDs, stored.ID)
		result.Changes = append(
			result.Changes,
			nodeTypeChange(FixedOutcomeCorrected, stored, corrected),
		)

		return nil
	}

	staged, err := stage(ctx, stored, corrected)
	if err != nil {
		return fixedNodeTypeFailure(
			ctx,
			"stage the correction audit of node type "+stored.ID.String(),
			err,
		)
	}

	replaced, err := store.Replace(staged, stored, corrected)
	if err != nil {
		return fixedNodeTypeFailure(ctx, "correct node type "+stored.ID.String(), err)
	}

	if !replaced {
		result.Conflicted++
		result.ConflictedIDs = append(result.ConflictedIDs, stored.ID)
		result.Changes = append(
			result.Changes,
			nodeTypeChange(FixedOutcomeConflicted, stored, corrected),
		)

		return nil
	}

	result.Corrected++
	result.CorrectedIDs = append(result.CorrectedIDs, stored.ID)
	result.Changes = append(
		result.Changes,
		nodeTypeChange(FixedOutcomeCorrected, stored, corrected),
	)
	telemetry.L(ctx).InfoContext(
		ctx,
		"metadata.fixed_node_type.corrected",
		slog.String("org_id", stored.OrgID.String()),
		slog.String("node_type_id", stored.ID.String()),
		slog.String("type_key", stored.TypeKey),
	)

	return nil
}

// seededNodeTypes caches seeded node types by ID for one organization.
// When lookup requests a different organization, seededNodeTypes replaces
// the cached node types.
type seededNodeTypes struct {
	orgID uuid.UUID
	byID  map[uuid.UUID]*node.Type
}

func (s *seededNodeTypes) lookup(orgID, typeID uuid.UUID) *node.Type {
	if s.byID == nil || s.orgID != orgID {
		types := defaultNodeTypes(orgID)

		s.orgID, s.byID = orgID, make(map[uuid.UUID]*node.Type, len(types))
		for _, nodeType := range types {
			s.byID[nodeType.ID] = nodeType
		}
	}

	return s.byID[typeID]
}

func fixedNodeTypeFailure(ctx context.Context, operation string, err error) error {
	slog.ErrorContext(
		ctx,
		"metadata.fixed_node_type.correction_failed",
		slog.String("err", err.Error()),
	)

	return fmt.Errorf("correct fixed node types: %s: %w", operation, err)
}
