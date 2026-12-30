package node

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ReferenceStrategy selects how a Type derives human-readable references
// for display and MCP input. UUID remains the canonical node identity.
type ReferenceStrategy string

const (
	// ReferenceUUIDOnly identifies a node by UUID alone.
	ReferenceUUIDOnly ReferenceStrategy = "uuid_only"
	// ReferenceScopedSequence uses a sequence within a scope.
	ReferenceScopedSequence ReferenceStrategy = "scoped_sequence"
	// ReferenceScopedProperty uses a property value within a scope.
	ReferenceScopedProperty ReferenceStrategy = "scoped_property"
)

// ReferenceConfig defines a Type's human-readable reference contract.
// Property specifies the canonical property when Strategy uses property
// lookup.
type ReferenceConfig struct {
	Strategy ReferenceStrategy `json:"strategy"`
	Property string            `json:"property,omitempty"`
}

// Type defines a type in the extensibility hierarchy. Type records
// are themselves nodes of NodeType "node_type" in the same FDB key space as
// any other node. This is configuration metadata, not runtime data.
type Type struct {
	ID             uuid.UUID   `json:"id"`
	OrgID          uuid.UUID   `json:"org_id"`
	Name           string      `json:"name"`
	Slug           string      `json:"slug"`
	Color          string      `json:"color"`
	Icon           string      `json:"icon"`
	AllowedOps     []Op        `json:"allowed_ops"`
	PropertyDefIDs []uuid.UUID `json:"property_def_ids"`
	PluralSlug     string      `json:"plural_slug,omitempty"`
	// IsBuiltin marks seeded types that MCP tools cannot delete.
	IsBuiltin bool `json:"is_builtin,omitempty"`
	// TypeKey is the stable internal dispatch key. Users can edit Slug and
	// PluralSlug for display and tool names, but cannot edit TypeKey.
	TypeKey      string   `json:"type_key,omitempty"`
	Features     Features `json:"features,omitempty"`
	CanContain   []string `json:"can_contain,omitempty"`
	CanLiveUnder []string `json:"can_live_under,omitempty"`
	// Reference declares how humans and MCP callers can refer to nodes of this
	// type without using UUIDs. Runtime code interprets the strategy without
	// branching on concrete slugs or built-in type names.
	Reference ReferenceConfig `json:"reference"`
	// ReferenceTemplates declare the rendered references this type owns.
	ReferenceTemplates []ReferenceTemplate `json:"reference_templates,omitempty"`
	// DefaultChildren specifies nodes to create automatically under new
	// instances. An empty list disables automatic child creation. Seed metadata
	// can supply starter states for projects without hardcoded state names in
	// runtime code.
	DefaultChildren []DefaultChild `json:"default_children,omitempty"`
}

// DefaultChild specifies a child to create automatically. Creation merges
// its Props into the child's properties.
type DefaultChild struct {
	TypeKey string                     `json:"type_key"`
	Name    string                     `json:"name"`
	Props   map[string]json.RawMessage `json:"props,omitempty"`
}

// BuildTypeIndex creates a lookup map from TypeKey to Type.
//
// The type key identifies each entry.
//
//	{"issue":{"type_key":"issue"}}
func BuildTypeIndex(types []*Type) map[string]*Type {
	bySlug := make(map[string]*Type, len(types))
	for _, nt := range types {
		if nt.TypeKey != "" {
			bySlug[nt.TypeKey] = nt
		}
	}

	return bySlug
}

// PrimaryReferenceTemplate returns this type's human-readable reference
// template.
//
// A node type can declare a template for a reference such as this one.
//
//	"ABC-42"
func (n *Type) PrimaryReferenceTemplate() *ReferenceTemplate {
	for index := range n.ReferenceTemplates {
		if n.ReferenceTemplates[index].IsPrimary {
			return &n.ReferenceTemplates[index]
		}
	}

	return nil
}

// Node stores the primary record for every entity. Props stores
// product-specific values as JSON keyed by PropertyDef name. Relationship
// records connect nodes. Universal struct fields must also apply to nodes in
// other products using this architecture, such as a CMS, CRM, or game
// engine.
type Node struct {
	ID        uuid.UUID                  `json:"id"`
	OrgID     uuid.UUID                  `json:"org_id"`
	NodeType  string                     `json:"node_type"`
	Name      string                     `json:"name"`
	Props     map[string]json.RawMessage `json:"props,omitempty"`
	CreatedBy uuid.UUID                  `json:"created_by"`
	UpdatedBy uuid.UUID                  `json:"updated_by"`
	CreatedAt time.Time                  `json:"created_at"`
	UpdatedAt time.Time                  `json:"updated_at"`
}

// Relationship is a directed edge between nodes. RelationType specifies its
// meaning, such as assigned_to, labeled_with, or child_of. Relationships
// replace dedicated join records for assignments, labels, hierarchy, and
// reactions. Users can define relation types without storage-layer special
// cases.
type Relationship struct {
	OrgID        uuid.UUID                  `json:"org_id"`
	SourceID     uuid.UUID                  `json:"source_id"`
	RelationType string                     `json:"relation_type"`
	TargetID     uuid.UUID                  `json:"target_id"`
	CreatedBy    uuid.UUID                  `json:"created_by"`
	CreatedAt    time.Time                  `json:"created_at"`
	Props        map[string]json.RawMessage `json:"props,omitempty"`
}

// Built-in features use these seeded relation types. Callers can define
// others.
const (
	RelAssignedTo  = "assigned_to"
	RelLabeledWith = "labeled_with"
	RelChildOf     = "child_of"
	RelWatches     = "watches"
	RelMentionedIn = "mentioned_in"
	RelReactedTo   = "reacted_to"
	RelCommentOf   = "comment_of"
	RelActivityOn  = "activity_on"
	RelActorOf     = "actor_of"
)
