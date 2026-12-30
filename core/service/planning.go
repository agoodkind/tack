package service

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
)

// createPlan prepares the checked mutation that creates node id of type nt
// from in.
func (s *NodeService) createPlan(
	ctx context.Context,
	log *slog.Logger,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	nodeType *node.Type,
	schema node.SchemaSnapshot,
	input CreateInput,
) (*node.MutationPlan, error) {
	props, err := s.prepareCreateProps(ctx, log, orgID, nodeType, input)
	if err != nil {
		return nil, err
	}

	referenceKeys, err := s.referenceKeysFor(ctx, orgID, nodeType, input.ScopeID, props)
	if err != nil {
		return nil, err
	}

	parentRecords, err := s.parentGraph(ctx, orgID, nodeID, input.ParentID)
	if err != nil {
		return nil, err
	}

	referenceRecords, err := s.referenceGraph(ctx, orgID, schema.Schema, props)
	if err != nil {
		return nil, err
	}

	relationships, err := createRelationships(ctx, nodeID, input)
	if err != nil {
		return nil, err
	}

	var parent *node.ParentChange
	if input.ParentID != uuid.Nil {
		parent = &node.ParentChange{TargetID: input.ParentID}
	}

	name := input.Name

	return &node.MutationPlan{
		OrgID:    orgID,
		NodeID:   nodeID,
		NodeType: nodeType.TypeKey,
		ActorID:  input.ActorID,
		Source: node.SourceExpectation{
			Absent:        true,
			PrimaryDigest: node.Digest{},
		},
		MetadataEpoch: schema.MetadataEpoch,
		Graph: node.GraphExpectation{
			Records:       sortedGraphRecords(parentRecords, referenceRecords),
			Relationships: nil,
			Incoming:      nil,
		},
		Name:          &name,
		Props:         props,
		Parent:        parent,
		ReferenceKeys: referenceKeys,
		Relationships: node.RelationshipChanges{Add: relationships, Remove: nil},
		Idempotency:   createIdempotencyRecord(input, nodeID, clock.Now().UTC()),
	}, nil
}
