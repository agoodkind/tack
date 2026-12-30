package node

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// NodeCleanupScheduler enqueues asynchronous FDB cleanup for a soft-deleted node.
type NodeCleanupScheduler interface {
	Schedule(ctx context.Context, orgID, nodeID uuid.UUID) error
}

// NodeDeleter deletes a node and every hierarchy descendant of the node in
// bounded transactions. A node is a hierarchy descendant when a chain of
// edges leads from it to the deleted node, and NodeType metadata (the
// source's CanLiveUnder list or the target's CanContain list) places the
// source of each edge under its target.
type NodeDeleter interface {
	// StartSubtreeDelete stores a new job record with job.RootID as the only
	// stack entry and the encoded audit operation from ctx. It returns an error
	// when audit.RequireMutationContext cannot read a valid operation from ctx.
	StartSubtreeDelete(ctx context.Context, job *SubtreeDeleteJob) error
	// DeleteSubtreeStep runs one bounded step of the job. The step deletes
	// one node, adds one hierarchy child to the stack, or clears one page of
	// edges of a node with more edges than one step reads. The step writes
	// one change event for each changed node or relationship, with the actor and
	// operation ID from the job record.
	DeleteSubtreeStep(ctx context.Context, jobID uuid.UUID) (SubtreeDeleteProgress, error)
	// SubtreeDelete reads one job record. A missing record returns nil.
	SubtreeDelete(ctx context.Context, jobID uuid.UUID) (*SubtreeDeleteJob, error)
	// SubtreeDeletes reads at most limit job records after the job ID after,
	// in job ID order. uuid.Nil reads from the first job.
	SubtreeDeletes(ctx context.Context, after uuid.UUID, limit int) ([]*SubtreeDeleteJob, error)
	// ClearSubtreeDelete removes the record of one finished job.
	ClearSubtreeDelete(ctx context.Context, jobID uuid.UUID) error
}

// TypeRepository manages NodeType definitions.
type TypeRepository interface {
	Set(ctx context.Context, nt *NodeType) error
	Get(ctx context.Context, orgID, typeID uuid.UUID) (*NodeType, error)
	List(ctx context.Context, orgID uuid.UUID) ([]*NodeType, error)
	Delete(ctx context.Context, orgID, typeID uuid.UUID) error
}

// PropertyDefRepository manages PropertyDef records.
type PropertyDefRepository interface {
	Set(ctx context.Context, def *PropertyDef) error
	Get(ctx context.Context, orgID, defID uuid.UUID) (*PropertyDef, error)
	List(ctx context.Context, orgID uuid.UUID) ([]*PropertyDef, error)
	Delete(ctx context.Context, orgID, defID uuid.UUID) error
}

// RelationshipChanges describes relationship mutations applied with a node update.
type RelationshipChanges struct {
	// Add lists relationships written in the same transaction as the node update.
	Add []*Relationship
	// Remove lists relationships cleared in the same transaction as the node update.
	Remove []*Relationship
}

// ReferenceKey identifies one rendered reference owned by a node.
type ReferenceKey struct {
	// TemplateName identifies the declaring reference template.
	TemplateName string
	// Encoded is the template's rendered reference.
	Encoded string
}

// NodeRepository is the single write path for nodes. CreateAtomic writes the
// node primary record, the view, the resolve record, property indexes for
// indexed Props, and all provided relationships in a single FDB transaction.
//
// No concept-specific parameters (no assigneeIDs, no labelIDs, no state
// transitions). Callers pass Props and Relationships directly.
type NodeRepository interface {
	// Get returns a node by primary key. Returns nil, nil if not found.
	Get(ctx context.Context, orgID, nodeID uuid.UUID) (*Node, error)

	// Set overwrites an existing node and view but does NOT reconcile the
	// secondary property indexes. Use UpdateAtomic on every user-facing
	// update path. Set is correct only when the caller has already
	// reconciled indexes externally.
	Set(ctx context.Context, n *Node, view *NodeView) error

	// UpdateAtomic overwrites the node and view and reconciles the secondary
	// property indexes against oldProps for each name in indexedProps.
	//
	// referenceKeys controls reference ownership: nil leaves the node's
	// existing claims untouched, a non-nil slice replaces them, and a non-nil
	// empty slice releases them all. A duplicate reference rolls the whole
	// update back, so concurrent readers never see a half-rotated index.
	UpdateAtomic(
		ctx context.Context,
		n *Node,
		view *NodeView,
		oldProps map[string]json.RawMessage,
		indexedProps []string,
		referenceKeys []ReferenceKey,
		relationshipChanges ...RelationshipChanges,
	) error

	// Delete removes the primary node, view, resolve record, all property
	// indexes, and all relationships where the node is source or target in
	// bounded FoundationDB transactions.
	Delete(ctx context.Context, orgID, nodeID uuid.UUID) error

	// SetReferenceKeys replaces the rendered references owned by a node.
	SetReferenceKeys(ctx context.Context, orgID, nodeID uuid.UUID, keys []ReferenceKey) error

	// LookupReference returns the node owning a rendered reference.
	// It returns uuid.Nil and nil when no node owns the reference.
	LookupReference(
		ctx context.Context,
		orgID uuid.UUID,
		templateName string,
		encoded string,
	) (uuid.UUID, error)

	// CreateAtomic writes a new node plus its initial relationships in one FDB
	// transaction. Used by NodeService.Create. Sequence allocation (if the node
	// declares FeatureHasSequenceID) is the caller's responsibility; the caller
	// sets the sequence value in Props before calling CreateAtomic.
	//
	// indexedProps names the subset of Props that should receive a secondary
	// property index entry. The caller resolves this from the PropertyDef
	// registry before calling; the storage layer does not read PropertyDefs.
	CreateAtomic(
		ctx context.Context,
		n *Node,
		view *NodeView,
		rels []*Relationship,
		indexedProps []string,
		referenceKeys []ReferenceKey,
		idempotency *IdempotencyRecord,
	) error

	// ListByProperty returns all nodes where the given property equals value.
	// Only works for PropertyDefs with Indexed=true. NodeType scoping is an
	// optimization: pass empty to scan across types.
	ListByProperty(
		ctx context.Context,
		orgID uuid.UUID,
		nodeType string,
		propName string,
		value json.RawMessage,
	) ([]*Node, error)

	// AllocateSequence atomically increments a counter keyed by (orgID, scopeNodeID, nodeType)
	// and returns the next value. The scopeNodeID is the container (typically a
	// project node) under which sequence numbers are unique.
	AllocateSequence(
		ctx context.Context,
		orgID uuid.UUID,
		scopeNodeID uuid.UUID,
		nodeType string,
	) (int64, error)

	// AllocateSequenceByKey atomically increments and returns counterKey.
	AllocateSequenceByKey(ctx context.Context, orgID uuid.UUID, counterKey string) (int64, error)

	// SeedSequenceByKey raises counterKey to value without lowering it.
	SeedSequenceByKey(ctx context.Context, orgID uuid.UUID, counterKey string, value int64) error

	// LookupIdempotencyKey returns the record stamped under (orgID, key). A nil
	// record and nil error mean the key has not been seen.
	LookupIdempotencyKey(
		ctx context.Context,
		orgID uuid.UUID,
		key string,
	) (*IdempotencyRecord, error)
}

// RelationshipRepository manages edges between nodes. Every dedicated
// concept-specific join (assignments, labels-on-nodes, containment, watchers,
// mentions, reactions, comments) is expressed as a Relationship with an
// appropriate RelationType string.
type RelationshipRepository interface {
	Add(ctx context.Context, rel *Relationship) error
	Remove(
		ctx context.Context,
		orgID uuid.UUID,
		sourceID uuid.UUID,
		relationType string,
		targetID uuid.UUID,
	) error

	// ListBySource returns all relationships originating from sourceID, optionally
	// filtered by relationType (empty string = all types).
	ListBySource(
		ctx context.Context,
		orgID uuid.UUID,
		sourceID uuid.UUID,
		relationType string,
	) ([]*Relationship, error)

	// ListByTarget returns all relationships pointing to targetID, optionally
	// filtered by relationType (empty string = all types).
	ListByTarget(
		ctx context.Context,
		orgID uuid.UUID,
		targetID uuid.UUID,
		relationType string,
	) ([]*Relationship, error)
}
