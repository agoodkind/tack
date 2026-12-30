package node

import (
	"encoding/json"

	"github.com/google/uuid"
)

// PropertyType enumerates value shapes a PropertyDef can declare.
type PropertyType string

const (
	// PropertyTypeText stores text.
	PropertyTypeText PropertyType = "text"
	// PropertyTypeNumber stores a numeric value.
	PropertyTypeNumber PropertyType = "number"
	// PropertyTypeDate stores a calendar date.
	PropertyTypeDate PropertyType = "date"
	// PropertyTypeSelect stores one option key.
	PropertyTypeSelect PropertyType = "select"
	// PropertyTypeMultiSelect stores a list of option keys.
	PropertyTypeMultiSelect PropertyType = "multi_select"
	// PropertyTypeURL stores a web address.
	PropertyTypeURL PropertyType = "url"
	// PropertyTypeCheckbox stores a Boolean value.
	PropertyTypeCheckbox PropertyType = "checkbox"
	// PropertyTypeTimestamp stores a date and time.
	PropertyTypeTimestamp PropertyType = "timestamp"
	// PropertyTypeUUID stores a UUID.
	PropertyTypeUUID PropertyType = "uuid"
)

// EnumOption is one option in a select or multi-select property.
type EnumOption struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Color    string `json:"color,omitempty"`
	SortRank int32  `json:"sort_rank"`
}

// PropertyDef defines a property for node types. It applies to all types
// when AppliesToFeatures is empty and otherwise to types with any listed
// feature. Property definitions do not depend on hardcoded type-name lists.
type PropertyDef struct {
	ID    uuid.UUID    `json:"id"`
	OrgID uuid.UUID    `json:"org_id"`
	Name  string       `json:"name"`
	Type  PropertyType `json:"type"`
	// AppliesToFeatures selects NodeTypes declaring any listed feature.
	// An empty list applies to every Type.
	AppliesToFeatures []string `json:"applies_to_features,omitempty"`
	// Indexed controls whether FDB maintains a secondary sort index on this
	// property.
	Indexed  bool         `json:"indexed"`
	Options  []EnumOption `json:"options,omitempty"` // for select / multi_select
	Required bool         `json:"required"`
	// DefaultValue stores a literal JSON default for non-reference property
	// values.
	DefaultValue json.RawMessage `json:"default_value,omitempty"`
	// DefaultReference stores a human-reference default resolved through the
	// target Type Reference contract for UUID-valued properties.
	DefaultReference *PropertyDefaultReference `json:"default_reference,omitempty"`
	// ReferenceTargetTypeKey specifies the Type that resolves human
	// references for UUID-valued properties. An empty value treats UUIDs as
	// opaque.
	ReferenceTargetTypeKey string `json:"reference_target_type_key,omitempty"`
	// Search declares the explicit text projection for this property. A nil
	// value is incomplete metadata and blocks the initial search rebuild.
	Search *SearchProjection `json:"search"`
}

// These namespaces make workspace and system-property IDs reproducible from
// stable org and property or address inputs across resets.
var (
	workspaceNamespace = uuid.MustParse("0a6f7572-cafe-dead-beef-000000000002")
	systemPropNS       = uuid.MustParse("7ac0face-dead-beef-cafe-000000000000")
)

// NewOrgID returns a fresh UUIDv7 independently of the org's slug or
// address.
//
// Tenants sharing a slug receive different IDs and FDB key prefixes
// (TACK-230).
//
//	01950000-0000-7000-8000-000000000001
func NewOrgID() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}

// WorkspaceID returns the deterministic UUID for a workspace node under a
// given org, identified by address.
//
// Repeating the address under one organization preserves the workspace ID.
//
//	Effect: Two lookups identify one workspace.
func WorkspaceID(orgID uuid.UUID, address string) uuid.UUID {
	return uuid.NewSHA1(workspaceNamespace, []byte(orgID.String()+":"+address))
}

// SystemPropID derives an org-specific UUID for a built-in property
// definition.
//
// Seed and migrations use it to compute stable IDs without FDB reads.
//
//	Effect: The seed updates the existing definition.
func SystemPropID(orgID uuid.UUID, propName string) uuid.UUID {
	return uuid.NewSHA1(systemPropNS, []byte(orgID.String()+":"+propName))
}
