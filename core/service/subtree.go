package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// startSubtreeDelete stores a new job record for nodeID and runs its steps
// within budget. A zero budget runs until the job finishes.
func (s *NodeService) startSubtreeDelete(
	ctx context.Context,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	actorID uuid.UUID,
	budget time.Duration,
) (DeleteResult, error) {
	none := DeleteResult{JobID: uuid.Nil, Deleted: 0, Moved: 0, State: node.SubtreeDeleteRunning}
	jobID, err := uuid.NewV7()
	if err != nil {
		slog.ErrorContext(ctx, "node.delete_failed", slog.String("err", err.Error()))

		return none, fmt.Errorf("create the delete job id for node %s: %w", nodeID, err)
	}

	job := &node.SubtreeDeleteJob{
		ID:        jobID,
		OrgID:     orgID,
		RootID:    nodeID,
		ActorID:   actorID,
		Stack:     nil,
		Deleted:   0,
		UpdatedAt: time.Time{},
	}
	if err := s.deleter.StartSubtreeDelete(ctx, job); err != nil {
		slog.ErrorContext(ctx, "node.delete_failed", slog.String("err", err.Error()))

		return none, fmt.Errorf("start the delete of node %s: %w", nodeID, err)
	}

	result, err := s.runSubtreeDelete(ctx, jobID, budget)
	if err != nil {
		return none, err
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"node.deleted",
		slog.String("node_id", nodeID.String()),
		slog.Int("deleted", result.Deleted),
		slog.Int("moved", result.Moved),
		slog.String("job_id", jobID.String()),
		slog.String("state", string(result.State)),
	)

	return result, nil
}

// runSubtreeDelete runs steps of one job until the job reports Done or the
// budget ends. A zero budget runs until Done.
func (s *NodeService) runSubtreeDelete(
	ctx context.Context,
	jobID uuid.UUID,
	budget time.Duration,
) (DeleteResult, error) {
	started := clock.Now()

	for {
		progress, err := s.deleter.DeleteSubtreeStep(ctx, jobID)
		if err != nil {
			slog.ErrorContext(
				ctx,
				"node.subtree_delete.step_failed",
				slog.String("err", err.Error()),
				slog.String("job_id", jobID.String()),
			)

			return DeleteResult{
					JobID:   jobID,
					Deleted: 0,
					Moved:   0,
					State:   node.SubtreeDeleteRunning,
				},
				fmt.Errorf("run a step of delete job %s: %w", jobID, err)
		}

		state := node.SubtreeDeleteRunning
		if progress.Done {
			state = node.SubtreeDeleteFinished
		}

		result := DeleteResult{
			JobID:   jobID,
			Deleted: progress.Deleted,
			Moved:   progress.Moved,
			State:   state,
		}
		if progress.Done || (budget > 0 && clock.Since(started) >= budget) {
			return result, nil
		}
	}
}
