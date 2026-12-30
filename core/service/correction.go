package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// correctDefinition counts the outcome for one stored definition. It
// applies the correction unless dryRun is true.
func correctDefinition(
	ctx context.Context,
	store FixedDefinitionStore,
	stage FixedDefinitionAudit,
	stored *node.PropertyDef,
	seed *node.PropertyDef,
	dryRun bool,
	result *FixedDefinitionResult,
) error {
	result.Scanned++
	corrected := correctedDefinition(stored, seed)
	identity := node.ProjectionIdentity{OrgID: stored.OrgID, PropertyDefID: stored.ID}
	if corrected == nil {
		result.Unchanged++

		return nil
	}

	if dryRun {
		result.Corrected++
		result.CorrectedIDs = append(result.CorrectedIDs, identity)
		result.Changes = append(
			result.Changes,
			definitionChange(FixedOutcomeCorrected, stored, corrected),
		)

		return nil
	}

	staged, err := stage(ctx, stored, corrected)
	if err != nil {
		return fixedDefinitionFailure(
			ctx,
			"stage the correction audit of definition "+stored.ID.String(),
			err,
		)
	}

	replaced, err := store.Replace(staged, stored, corrected)
	if err != nil {
		return fixedDefinitionFailure(ctx, "correct definition "+stored.ID.String(), err)
	}

	if !replaced {
		result.Conflicted++
		result.ConflictedIDs = append(result.ConflictedIDs, identity)
		result.Changes = append(
			result.Changes,
			definitionChange(FixedOutcomeConflicted, stored, corrected),
		)

		return nil
	}

	result.Corrected++
	result.CorrectedIDs = append(result.CorrectedIDs, identity)
	result.Changes = append(
		result.Changes,
		definitionChange(FixedOutcomeCorrected, stored, corrected),
	)
	telemetry.L(ctx).InfoContext(
		ctx,
		"metadata.fixed_definition.corrected",
		slog.String("org_id", stored.OrgID.String()),
		slog.String("property_definition_id", stored.ID.String()),
		slog.String("name", stored.Name),
	)

	return nil
}

// correctedDefinition returns a copy of stored with the seeded
// corrections. It returns nil when seed is nil or the stored definition
// does not need correction.
func correctedDefinition(stored, seed *node.PropertyDef) *node.PropertyDef {
	if seed == nil {
		return nil
	}

	next := *stored
	changed := false
	if seed.Search != nil && !seed.Search.Include &&
		(stored.Search == nil || stored.Search.Include) {
		exclusion := *seed.Search
		next.Search = &exclusion
		changed = true
	}

	if widensApplicability(stored.AppliesToFeatures, seed.AppliesToFeatures) &&
		!sameFeatures(stored.AppliesToFeatures, seed.AppliesToFeatures) {
		next.AppliesToFeatures = slices.Clone(seed.AppliesToFeatures)
		changed = true
	}

	if !changed {
		return nil
	}

	return &next
}

// widensApplicability returns true when seeded is empty, or when stored
// is not empty and every feature in stored appears in seeded.
func widensApplicability(stored, seeded []string) bool {
	if len(seeded) == 0 {
		return true
	}

	if len(stored) == 0 {
		return false
	}

	for _, feature := range stored {
		if !slices.Contains(seeded, feature) {
			return false
		}
	}

	return true
}

func sameFeatures(left, right []string) bool {
	sortedLeft, sortedRight := slices.Clone(left), slices.Clone(right)
	slices.Sort(sortedLeft)
	slices.Sort(sortedRight)

	return slices.Equal(sortedLeft, sortedRight)
}

// seededDefinitions caches one organization's seeded definitions by ID.
// The cache replaces its definitions when lookup requests a different
// organization.
type seededDefinitions struct {
	orgID uuid.UUID
	byID  map[uuid.UUID]*node.PropertyDef
}

func (s *seededDefinitions) lookup(orgID, definitionID uuid.UUID) (*node.PropertyDef, error) {
	if s.byID == nil || s.orgID != orgID {
		definitions, err := defaultPropertyDefs(orgID)
		if err != nil {
			return nil, err
		}

		s.orgID, s.byID = orgID, make(map[uuid.UUID]*node.PropertyDef, len(definitions))
		for _, definition := range definitions {
			s.byID[definition.ID] = definition
		}
	}

	return s.byID[definitionID], nil
}

func fixedDefinitionFailure(ctx context.Context, operation string, err error) error {
	slog.ErrorContext(
		ctx,
		"metadata.fixed_definition.correction_failed",
		slog.String("err", err.Error()),
	)

	return fmt.Errorf("correct fixed definitions: %s: %w", operation, err)
}
