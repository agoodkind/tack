package foundationdb

import (
	"context"
	"slices"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// findHierarchyChild returns the source of the first edge in edges that is a
// hierarchy child of top: a child_of edge from a node with top as its
// hierarchy parent under [node.HierarchyParent]. It also returns every edge
// before that child with a source that is not a hierarchy child. A node
// already on the stack is never a child, and the stack never contains one
// node twice. The returned child has Found false when edges contain no
// child.
func findHierarchyChild(
	ctx context.Context,
	transaction fdb.Transaction,
	job *node.SubtreeDeleteJob,
	top hierarchyNode,
	edges []deleteEdge,
	kinds map[string]*node.Type,
) (hierarchyNode, []deleteEdge, error) {
	none := hierarchyNode{ID: uuid.Nil, TypeKey: "", Kind: nil, Found: false}

	sourceIDs := make([]uuid.UUID, 0, len(edges))
	for _, edge := range edges {
		sourceIDs = append(sourceIDs, edge.SourceID)
	}

	sources, err := readHierarchyNodes(ctx, transaction, job.OrgID, sourceIDs, kinds)
	if err != nil {
		return none, nil, err
	}

	others := make([]deleteEdge, 0, len(edges))

	for position, source := range sources {
		isChild := edges[position].RelationType == node.RelChildOf && source.Found &&
			!slices.Contains(job.Stack, source.ID)
		if isChild {
			isChild, err = hasHierarchyParent(ctx, transaction, job.OrgID, source, top.ID)
			if err != nil {
				return none, nil, err
			}
		}

		if isChild {
			return source, others, nil
		}

		others = append(others, edges[position])
	}

	return none, others, nil
}

// advance processes the last node on job.Stack and updates job after the
// step. It records node and relationship changes in changes.
func (s *NodeDeleteStore) advance(
	ctx context.Context,
	transaction fdb.Transaction,
	job *node.SubtreeDeleteJob,
	changes *mutationAudit,
) error {
	topID := job.Stack[len(job.Stack)-1]
	kinds := make(map[string]*node.Type)
	resolved, err := readHierarchyNodes(ctx, transaction, job.OrgID, []uuid.UUID{topID}, kinds)
	if err != nil {
		return err
	}

	top := resolved[0]
	if !top.Found {
		job.Stack = job.Stack[:len(job.Stack)-1]

		return nil
	}

	incoming, err := readDeleteEdges(ctx, transaction, job.OrgID, topID, "", true)
	if err != nil {
		return err
	}

	outgoing, err := readDeleteEdges(ctx, transaction, job.OrgID, topID, "", false)
	if err != nil {
		return err
	}

	examined := incoming[:min(len(incoming), maxDeleteEdgePage)]
	child, others, err := findHierarchyChild(ctx, transaction, job, top, examined, kinds)
	if err != nil {
		return err
	}

	if child.Found {
		if err := s.takeChild(ctx, transaction, job, child, kinds, changes); err != nil {
			return err
		}

		return s.clearDeleteEdges(ctx, transaction, job.OrgID, others, changes)
	}

	if len(incoming) > maxDeleteEdgePage || len(outgoing) > maxDeleteEdgePage {
		page := make([]deleteEdge, 0, len(others)+maxDeleteEdgePage)
		page = append(page, others...)
		page = append(page, outgoing[:min(len(outgoing), maxDeleteEdgePage)]...)

		return s.clearDeleteEdges(ctx, transaction, job.OrgID, page, changes)
	}

	return s.deleteTop(ctx, transaction, job, top, changes)
}

// takeChild moves a direct child of the root to the root's parent when
// moveChild accepts it. Every other child joins the stack and is deleted
// with its descendants.
func (s *NodeDeleteStore) takeChild(
	ctx context.Context,
	transaction fdb.Transaction,
	job *node.SubtreeDeleteJob,
	child hierarchyNode,
	kinds map[string]*node.Type,
	changes *mutationAudit,
) error {
	moved := false
	if len(job.Stack) == 1 {
		var err error
		moved, err = s.moveChild(ctx, transaction, job, child, kinds, changes)
		if err != nil {
			return err
		}
	}

	if moved {
		job.Moved++

		return nil
	}

	job.Stack = append(job.Stack, child.ID)

	return nil
}
