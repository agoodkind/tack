package ops

import (
	"context"
	"fmt"
	"io"

	"goodkind.io/tack/core/domain/node"
)

// ProjectionBackfillRepository scans property definitions in bounded pages
// and sets a search projection only when a definition does not already have
// one.
type ProjectionBackfillRepository interface {
	ScanProjections(ctx context.Context, cursor string) ([]*node.PropertyDef, string, error)
	SetProjectionIfNil(
		ctx context.Context,
		definition *node.PropertyDef,
		projection node.SearchProjection,
	) (bool, error)
}

// RunSearchProjectionBackfill applies a sorted manifest.
//
// It never loads the whole manifest or every stored definition into memory.
//
//	"manifest.json"
func RunSearchProjectionBackfill(
	ctx context.Context,
	repository ProjectionBackfillRepository,
	manifest io.Reader,
	dryRun bool,
) (node.ProjectionBackfillResult, error) {
	reader, err := newProjectionManifestReader(ctx, manifest)
	if err != nil {
		return node.ProjectionBackfillResult{}, err
	}

	entry, err := reader.next(ctx)
	if err != nil {
		return node.ProjectionBackfillResult{}, err
	}

	var result node.ProjectionBackfillResult
	var cursor string

	for {
		definitions, next, scanErr := repository.ScanProjections(ctx, cursor)
		if scanErr != nil {
			wrapped := fmt.Errorf("scan property definitions after %q: %w", cursor, scanErr)

			return result, projectionFailure(ctx, "search.projection.scan_failed", wrapped)
		}

		entry, err = applyProjectionPage(
			ctx,
			repository,
			reader,
			definitions,
			entry,
			dryRun,
			&result,
		)
		if err != nil {
			return result, err
		}

		if next == "" {
			break
		}

		if next == cursor {
			return result, projectionFailure(
				ctx,
				"search.projection.cursor_stalled",
				errPropertyDefinitionScanCursorDidNotAdvance,
			)
		}

		cursor = next
	}

	if entry != nil {
		return result, unknownProjectionEntry(ctx, repository, *entry)
	}

	if err := reader.finish(ctx); err != nil {
		return result, err
	}

	if result.Missing != 0 {
		return result, projectionFailure(
			ctx,
			"search.projection.missing",
			&opsError{
				message: fmt.Sprintf(
					"manifest omits %d property definitions; first missing IDs: %v",
					result.Missing,
					result.MissingIDs,
				),
			},
		)
	}

	return result, nil
}

func applyProjectionPage(
	ctx context.Context,
	repository ProjectionBackfillRepository,
	reader *projectionManifestReader,
	definitions []*node.PropertyDef,
	entry *node.ProjectionManifestEntry,
	dryRun bool,
	result *node.ProjectionBackfillResult,
) (*node.ProjectionManifestEntry, error) {
	for _, definition := range definitions {
		if definition == nil {
			return entry, projectionFailure(
				ctx,
				"search.projection.nil_definition",
				errScannedNilPropertyDefinition,
			)
		}

		result.Scanned++
		if entry != nil && manifestEntryBeforeDefinition(*entry, definition) {
			return entry, unknownProjectionEntry(ctx, repository, *entry)
		}

		if entry == nil || entry.OrgID != definition.OrgID || entry.PropertyDefID != definition.ID {
			if definition.Search == nil {
				result.Missing++
				if len(result.MissingIDs) < projectionSampleLimit {
					result.MissingIDs = append(
						result.MissingIDs,
						node.ProjectionIdentity{
							OrgID:         definition.OrgID,
							PropertyDefID: definition.ID,
						},
					)
				}
			}

			continue
		}

		if err := applyProjectionEntry(
			ctx,
			repository,
			definition,
			*entry,
			dryRun,
			result,
		); err != nil {
			return entry, err
		}

		var err error
		entry, err = reader.next(ctx)
		if err != nil {
			return entry, err
		}
	}

	return entry, nil
}
