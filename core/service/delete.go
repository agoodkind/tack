package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// deleteRequestBudget bounds the time one Delete call spends on delete
// steps. A subtree that needs more time returns a running job, and the
// resume loop finishes it.
const deleteRequestBudget = 2 * time.Second

// DeleteResult reports one subtree delete job.
type DeleteResult struct {
	// JobID identifies the job. DeleteStatus reads it.
	JobID uuid.UUID
	// Deleted counts the nodes the job deleted so far, the root included
	// once the root is gone.
	Deleted int
	// Moved counts the direct children of the root that the job moved to
	// the root's parent so far.
	Moved int
	// State is running until the job deletes the root, then finished.
	State node.SubtreeDeleteState
}

// Delete removes the node.
//
// Each direct child of the node moves to the node's own parent when
// node.LivesUnder places the child's type under that parent's type. Delete
// deletes every other child with its descendants. The delete stores a job
// record in FoundationDB and runs bounded steps of the job for at most
// deleteRequestBudget. Each step writes one change event per changed node or
// relationship in the transaction that changes it. The events record the
// job's actor and operation ID. ResumeSubtreeDeletes finishes a job that is
// still running when the budget ends or the caller stops.
//
//	Before: project -> parent -> child
//	After: project -> child
func (s *NodeService) Delete(ctx context.Context, nodeID, actorID uuid.UUID) (DeleteResult, error) {
	ctx, span := telemetry.StartSpan(
		ctx,
		"service.node.delete",
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.String("node.id", nodeID.String())),
	)
	defer span.End()
	ctx = telemetry.WithTraceLogger(
		ctx,
		slog.String("node_id", nodeID.String()),
		slog.String("actor_id", actorID.String()),
	)
	none := DeleteResult{JobID: uuid.Nil, Deleted: 0, Moved: 0, State: node.SubtreeDeleteRunning}

	existing, err := s.reader.Get(ctx, nodeID)
	if err != nil {
		slog.ErrorContext(ctx, "node.delete_failed", slog.String("err", err.Error()))

		return none, fmt.Errorf("read node %s to delete it: %w", nodeID, err)
	}

	if existing == nil {
		return none, domain.ErrNotFound
	}

	snapshot, _, err := s.readMutationSnapshot(ctx, existing.OrgID, nodeID)
	if err != nil {
		return none, err
	}

	if !snapshot.Exists {
		return none, domain.ErrNotFound
	}

	if deletesAlone(snapshot) {
		return s.deleteNode(ctx, snapshot, actorID)
	}

	return s.startSubtreeDelete(ctx, existing.OrgID, nodeID, actorID, deleteRequestBudget)
}

// DeleteSubtree removes the node the way Delete does and runs the job until
// it finishes.
//
// The job stores the encoded audit operation from ctx. Each step records the
// actor and operation ID from that stored operation.
//
//	State: "finished"
func (s *NodeService) DeleteSubtree(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	actorID uuid.UUID,
) (DeleteResult, error) {
	return s.startSubtreeDelete(ctx, orgID, nodeID, actorID, 0)
}
