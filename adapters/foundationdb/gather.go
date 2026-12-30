package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
)

func readRepairEvidence(
	ctx context.Context,
	transaction fdb.Transaction,
	request RepairEvidenceRequest,
) (RepairEvidence, error) {
	evidence := RepairEvidence{
		Node: RepairNodeRecord{
			NodeID:   request.NodeID,
			Found:    false,
			OrgID:    uuid.Nil,
			NodeType: "",
			Primary:  nil,
			ParentID: uuid.Nil,
		},
		Outgoing:      nil,
		Incoming:      nil,
		Related:       nil,
		Chain:         nil,
		Cycle:         false,
		MetadataEpoch: 0,
	}
	current, err := readRepairNode(ctx, transaction, request.NodeID)
	if err != nil || !current.Found {
		return evidence, err
	}

	evidence.Node = current
	evidence.Outgoing, err = readRepairEdges(ctx, transaction, current, false)
	if err != nil {
		return evidence, err
	}

	evidence.Incoming, err = readRepairEdges(ctx, transaction, current, true)
	if err != nil {
		return evidence, err
	}

	evidence.MetadataEpoch, err = readSearchCounter(ctx, transaction, searchEpochKey(current.OrgID))
	if err != nil {
		return evidence, err
	}

	related := newRepairRelatedSet()

	for _, edge := range evidence.Outgoing {
		related.add(edge.TargetID)
	}

	for _, edge := range evidence.Incoming {
		related.add(edge.SourceID)
	}

	for _, nodeID := range request.Related {
		related.add(nodeID)
	}

	start := request.ParentID
	if start == uuid.Nil {
		start = current.ParentID
	}

	evidence.Chain, evidence.Cycle, err = readRepairChain(
		ctx,
		transaction,
		request.NodeID,
		start,
		related,
	)
	if err != nil {
		return evidence, err
	}

	evidence.Related, err = related.read(ctx, transaction)

	return evidence, err
}

func readRepairChain(
	ctx context.Context,
	transaction fdb.Transaction,
	nodeID uuid.UUID,
	start uuid.UUID,
	related *repairRelatedSet,
) ([]uuid.UUID, bool, error) {
	chain := []uuid.UUID{}
	visited := map[uuid.UUID]bool{nodeID: true}

	for ancestorID := start; ancestorID != uuid.Nil; {
		if visited[ancestorID] {
			return chain, true, nil
		}

		visited[ancestorID] = true
		chain = append(chain, ancestorID)
		ancestor, err := readRepairNode(ctx, transaction, ancestorID)
		if err != nil {
			return chain, false, err
		}

		related.store(ancestor)
		if !ancestor.Found {
			return chain, false, nil
		}

		ancestorID, err = readGraphParent(ctx, transaction, ancestor.OrgID, ancestor.NodeID)
		if err != nil {
			return chain, false, err
		}
	}

	return chain, false, nil
}
