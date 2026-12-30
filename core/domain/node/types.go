package node

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Op enumerates the operations that can be enabled on a node type.
type Op string

const (
	// OpCreate enables node creation.
	OpCreate Op = "create"
	// OpRead enables reads of individual nodes.
	OpRead Op = "read"
	// OpList enables listing nodes.
	OpList Op = "list"
	// OpUpdate enables changes to existing nodes.
	OpUpdate Op = "update"
	// OpDelete enables node deletion.
	OpDelete Op = "delete"
)

// AllOps is the default set of allowed operations for a new node type.
var AllOps = []Op{OpCreate, OpRead, OpList, OpUpdate, OpDelete}

// Feature strings declare extensible capabilities on a Type. Runtime
// code uses features to select properties, relationships, and MCP tools.
const (
	FeatureHasWorkflowStates       = "has_workflow_states"        // supports a workflow-state property
	FeatureHasAssignees            = "has_assignees"              // supports assigned_to relationships
	FeatureHasSequenceID           = "has_sequence_id"            // supports a sequence property
	FeatureIsContainer             = "is_container"               // can contain child nodes
	FeatureHasDueDates             = "has_due_dates"              // supports start_date / due_date properties
	FeatureHasComments             = "has_comments"               // supports child comment nodes
	FeatureHasActivity             = "has_activity"               // emits activity nodes on write
	FeatureIsEntryPoint            = "is_entry_point"             // top-level MCP entry (workspace today)
	FeatureIsScope                 = "is_scope"                   // defines an FDB key scope level
	FeatureExcludeFromGenericTools = "exclude_from_generic_tools" // skip generic CRUD tool registration
)

// Features is a set of capability strings on a Type.
type Features []string

// Has reports whether the feature set includes the given feature.
//
// A set with an address feature matches that feature.
//
//	["has_address"]
func (f Features) Has(feat string) bool {
	return slices.Contains(f, feat)
}

// HasAny reports whether the feature set includes any of the given
// features.
//
// An empty request cannot match a feature.
//
//	false
func (f Features) HasAny(feats ...string) bool {
	return slices.ContainsFunc(feats, f.Has)
}

// UnmarshalJSON handles the legacy uint32 bitmask and the current []string
// format.
//
// The bitmask support exists to read pre-migration FDB records; new writes
// always produce []string.
//
//	["has_address"]
func (f *Features) UnmarshalJSON(data []byte) error {
	var ss []string
	if err := json.Unmarshal(data, &ss); err == nil {
		*f = ss

		return nil
	}

	var bits uint32
	if err := json.Unmarshal(data, &bits); err != nil {
		return fmt.Errorf("decode feature mask: %w", err)
	}

	mapping := []struct {
		bit  uint32
		name string
	}{
		{1 << 0, FeatureHasAddress},
		{1 << 1, FeatureHasWorkflowStates},
		{1 << 2, FeatureHasAssignees},
		{1 << 3, FeatureHasSequenceID},
		{1 << 4, FeatureIsContainer},
		{1 << 5, FeatureHasDueDates},
		{1 << 6, FeatureHasComments},
		{1 << 7, FeatureHasActivity},
		{1 << 8, FeatureIsEntryPoint},
		{1 << 9, FeatureIsScope},
		{1 << 10, FeatureExcludeFromGenericTools},
	}
	var out Features

	for _, m := range mapping {
		if bits&m.bit != 0 {
			out = append(out, m.name)
		}
	}

	*f = out

	return nil
}
