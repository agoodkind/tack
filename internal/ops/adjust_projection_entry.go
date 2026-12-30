package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

func applyProjectionEntry(
	ctx context.Context,
	repository ProjectionBackfillRepository,
	definition *node.PropertyDef,
	entry node.ProjectionManifestEntry,
	dryRun bool,
	result *node.ProjectionBackfillResult,
) error {
	if definition.Search != nil {
		if !searchProjectionsEqual(*definition.Search, entry.Search) {
			return projectionFailure(
				ctx,
				"search.projection.conflict",
				&opsError{
					message: fmt.Sprintf(
						"property definition %s already has a different projection",
						definition.ID,
					),
				},
			)
		}

		result.Unchanged++

		return nil
	}

	if dryRun {
		result.Changed++
		if len(result.PlannedIDs) < projectionSampleLimit {
			result.PlannedIDs = append(
				result.PlannedIDs,
				node.ProjectionIdentity{OrgID: definition.OrgID, PropertyDefID: definition.ID},
			)
		}

		return nil
	}

	writeContext, err := stageProjectionAudit(ctx, definition)
	if err != nil {
		return err
	}

	changed, err := repository.SetProjectionIfNil(writeContext, definition, entry.Search)
	if err != nil {
		wrapped := fmt.Errorf("set projection for property definition %s: %w", definition.ID, err)

		return projectionFailure(ctx, "search.projection.set_failed", wrapped)
	}

	if changed {
		result.Changed++
		if len(result.AppliedIDs) < projectionSampleLimit {
			result.AppliedIDs = append(
				result.AppliedIDs,
				node.ProjectionIdentity{OrgID: definition.OrgID, PropertyDefID: definition.ID},
			)
		}
	} else {
		result.Unchanged++
	}

	return nil
}

func manifestEntryBeforeDefinition(
	entry node.ProjectionManifestEntry,
	definition *node.PropertyDef,
) bool {
	if entry.OrgID != definition.OrgID {
		return entry.OrgID.String() < definition.OrgID.String()
	}

	return entry.PropertyDefID.String() < definition.ID.String()
}

func unknownProjectionEntry(
	ctx context.Context,
	repository ProjectionBackfillRepository,
	entry node.ProjectionManifestEntry,
) error {
	var cursor string

	for {
		definitions, next, err := repository.ScanProjections(ctx, cursor)
		if err != nil {
			wrapped := fmt.Errorf(
				"check organization for property definition %s: %w",
				entry.PropertyDefID,
				err,
			)

			return projectionFailure(ctx, "search.projection.scan_failed", wrapped)
		}

		for _, definition := range definitions {
			if definition.ID == entry.PropertyDefID && definition.OrgID != entry.OrgID {
				return projectionFailure(
					ctx,
					"search.projection.org_mismatch",
					&opsError{
						message: fmt.Sprintf(
							"property definition %s belongs to org %s, not manifest org %s",
							entry.PropertyDefID,
							definition.OrgID,
							entry.OrgID,
						),
					},
				)
			}
		}

		if next == "" {
			break
		}

		cursor = next
	}

	return projectionFailure(
		ctx,
		"search.projection.unknown",
		&opsError{
			message: fmt.Sprintf(
				"manifest property definition %s in org %s does not exist",
				entry.PropertyDefID,
				entry.OrgID,
			),
		},
	)
}

func searchProjectionsEqual(left, right node.SearchProjection) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)

	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}

func projectionFailure(ctx context.Context, event string, wrapped error) error {
	if _, logged := errors.AsType[node.LoggedProjectionError](wrapped); !logged {
		telemetry.L(ctx).ErrorContext(ctx, event, slog.String("err", wrapped.Error()))
	}

	return wrapped
}
