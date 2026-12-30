package node

import (
	"context"

	"github.com/google/uuid"
)

// RelationshipRepository manages edges between nodes. Every dedicated
// concept-specific join (assignments, labels-on-nodes, containment,
// watchers, mentions, reactions, comments) is expressed as a Relationship
// with an appropriate RelationType string.
type RelationshipRepository interface {
	Add(ctx context.Context, rel *Relationship) error
	Remove(
		ctx context.Context,
		orgID uuid.UUID,
		sourceID uuid.UUID,
		relationType string,
		targetID uuid.UUID,
	) error

	// ListBySource returns all relationships originating from sourceID,
	// optionally filtered by relationType (empty string = all types).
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
