// Package service implements node, property, search, and seed operations
// for MCP tools, RPC handlers, and operator commands.
package service

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// FixedDefinitionStore scans stored property definitions in bounded pages
// and replaces a definition only if it still matches the scanned record.
type FixedDefinitionStore interface {
	ScanProjections(ctx context.Context, cursor string) ([]*node.PropertyDef, string, error)
	Replace(ctx context.Context, before, after *node.PropertyDef) (bool, error)
}

// FixedDefinitionAudit stages an audit event for the correction from
// before to after on the context it returns.
type FixedDefinitionAudit func(ctx context.Context, before, after *node.PropertyDef) (
	context.Context,
	error,
)

// FixedDefinitionResult counts scanned, corrected, unchanged, and
// conflicted definitions. A dry run counts definitions that need correction
// as corrected. A conflicted definition changed after the scan read it.
// Changes lists each corrected or conflicted definition's org ID, property
// definition ID, name, outcome, and before and after values only for fields
// that need correction. Dry runs and execute runs both populate Changes.
type FixedDefinitionResult struct {
	Scanned       int                       `json:"scanned"`
	Corrected     int                       `json:"corrected"`
	Unchanged     int                       `json:"unchanged"`
	Conflicted    int                       `json:"conflicted"`
	CorrectedIDs  []node.ProjectionIdentity `json:"corrected_ids,omitempty"`
	ConflictedIDs []node.ProjectionIdentity `json:"conflicted_ids,omitempty"`
	Changes       []FixedDefinitionChange   `json:"changes,omitempty"`
}

// CorrectFixedDefinitions uses ScanProjections to page through every stored
// property definition in every organization.
//
// It corrects definitions that have a seeded built-in ID. When the seed
// excludes the property from search, it writes that exclusion if the stored
// definition includes the property or lacks a search declaration. It writes
// the seeded AppliesToFeatures when the seeded list is empty, or when the
// stored list is not empty and every stored feature appears in the seeded
// list. A dry run does not write. For each correction, it calls stage and
// uses store.Replace to commit the definition and audit event only if the
// stored definition still matches the scanned record.
//
//	FixedDefinitionResult{Scanned: 12, Corrected: 2}
func CorrectFixedDefinitions(
	ctx context.Context,
	store FixedDefinitionStore,
	stage FixedDefinitionAudit,
	dryRun bool,
) (FixedDefinitionResult, error) {
	result := FixedDefinitionResult{
		Scanned:       0,
		Corrected:     0,
		Unchanged:     0,
		Conflicted:    0,
		CorrectedIDs:  nil,
		ConflictedIDs: nil,
		Changes:       nil,
	}
	seeded := seededDefinitions{orgID: uuid.Nil, byID: nil}
	cursor := ""

	for {
		definitions, next, err := store.ScanProjections(ctx, cursor)
		if err != nil {
			return result, fixedDefinitionFailure(
				ctx,
				"scan property definitions after cursor "+cursor,
				err,
			)
		}

		for _, stored := range definitions {
			seed, err := seeded.lookup(stored.OrgID, stored.ID)
			if err != nil {
				return result, fixedDefinitionFailure(
					ctx,
					"read seeded definitions of organization "+stored.OrgID.String(),
					err,
				)
			}

			if err := correctDefinition(
				ctx,
				store,
				stage,
				stored,
				seed,
				dryRun,
				&result,
			); err != nil {
				return result, err
			}
		}

		if next == "" {
			return result, nil
		}

		if next == cursor {
			return result, fixedDefinitionFailure(
				ctx,
				"scan property definitions",
				errTheScanCursorDidNotAdvance,
			)
		}

		cursor = next
	}
}
