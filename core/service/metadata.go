package service

import (
	"context"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// FixedNodeTypeStore scans stored node types in bounded pages. It replaces
// a node type only when the stored value still matches the scanned record.
type FixedNodeTypeStore interface {
	ScanTypes(ctx context.Context, cursor string) ([]*node.Type, string, error)
	Replace(ctx context.Context, before, after *node.Type) (bool, error)
}

// FixedNodeTypeAudit stages an audit event for the correction from before
// to after. It returns the context with the staged event.
type FixedNodeTypeAudit func(ctx context.Context, before, after *node.Type) (
	context.Context,
	error,
)

// FixedNodeTypeResult counts scanned, corrected, unchanged, and conflicted
// node types. During a dry run, it counts node types that need correction as
// corrected. A conflicted node type changed after the scan read it, or it is
// a guarded type that stores a CanLiveUnder value other than the earlier and
// current seeded values. Changes lists each corrected or conflicted node
// type's org ID, node type ID, type key, outcome, and CanLiveUnder values
// before and after correction. Dry runs and execute runs both populate
// Changes.
type FixedNodeTypeResult struct {
	Scanned       int                   `json:"scanned"`
	Corrected     int                   `json:"corrected"`
	Unchanged     int                   `json:"unchanged"`
	Conflicted    int                   `json:"conflicted"`
	CorrectedIDs  []uuid.UUID           `json:"corrected_ids,omitempty"`
	ConflictedIDs []uuid.UUID           `json:"conflicted_ids,omitempty"`
	Changes       []FixedNodeTypeChange `json:"changes,omitempty"`
}

// CorrectFixedNodeTypes calls ScanTypes to read every stored node type in
// every organization in bounded pages.
//
// It corrects node types with a seeded built-in ID through
// planNodeTypeCorrection, which replaces only CanLiveUnder. A dry run does
// not write. For each correction, CorrectFixedNodeTypes calls stage and uses
// store.Replace to commit the node type and audit event only when the stored
// node type still matches the scanned record.
//
//	Organization A: issue
//	Organization B: issue
func CorrectFixedNodeTypes(
	ctx context.Context,
	store FixedNodeTypeStore,
	stage FixedNodeTypeAudit,
	dryRun bool,
) (FixedNodeTypeResult, error) {
	result := FixedNodeTypeResult{
		Scanned:       0,
		Corrected:     0,
		Unchanged:     0,
		Conflicted:    0,
		CorrectedIDs:  nil,
		ConflictedIDs: nil,
		Changes:       nil,
	}
	seeded := seededNodeTypes{orgID: uuid.Nil, byID: nil}
	cursor := ""

	for {
		types, next, err := store.ScanTypes(ctx, cursor)
		if err != nil {
			return result, fixedNodeTypeFailure(ctx, "scan node types after cursor "+cursor, err)
		}

		for _, stored := range types {
			if err := correctNodeType(
				ctx,
				store,
				stage,
				stored,
				seeded.lookup(stored.OrgID, stored.ID),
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
			return result, fixedNodeTypeFailure(
				ctx,
				"scan node types",
				errTheScanCursorDidNotAdvance,
			)
		}

		cursor = next
	}
}
