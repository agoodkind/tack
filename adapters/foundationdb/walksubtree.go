package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// DeleteSubtreeStep runs one step of a subtree delete job in one
// transaction.
//
// The step examines the last node on the job's stack. When a hierarchy
// child of that node exists, the step adds the child to the stack. When the
// node has more edges than one step reads, the step clears one page of
// them. Otherwise the step deletes the node, writes its ledger event, and
// removes it from the stack. The step that empties the stack writes the
// finish time into the job record, and status reads return that record. A
// finished job or missing job record makes DeleteSubtreeStep report Done.
// Each step records node and relationship changes with the actor and
// operation ID from the job's encoded operation. It derives a base event ID
// from the operation ID and job ID. Each change event ID is a name-based
// UUID of that base ID, the change kind (create, update, or delete), and
// the record identity. A retried or resumed step writes the same event IDs.
//
//   - A step can add a child to the job stack.
func (s *NodeDeleteStore) DeleteSubtreeStep(
	ctx context.Context,
	jobID uuid.UUID,
) (node.SubtreeDeleteProgress, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.subtree_delete_step")(&operationErr)
	progress, operationErr := s.deleteSubtreeStep(ctx, jobID)

	return progress, operationErr
}

func (s *NodeDeleteStore) deleteSubtreeStep(
	ctx context.Context,
	jobID uuid.UUID,
) (node.SubtreeDeleteProgress, error) {
	var progress node.SubtreeDeleteProgress
	err := runNodeMutation(
		ctx,
		s.nodes.db,
		"subtree delete step of job "+jobID.String(),
		func(transaction fdb.Transaction) error {
			progress = node.SubtreeDeleteProgress{Deleted: 0, Moved: 0, Done: true}
			job, err := readDeleteJob(ctx, transaction, jobID)
			if err != nil || job == nil {
				return err
			}

			if job.Finished() {
				progress = node.SubtreeDeleteProgress{
					Deleted: job.Deleted,
					Moved:   job.Moved,
					Done:    true,
				}

				return nil
			}

			operation, err := jobOperation(ctx, job)
			if err != nil {
				return err
			}

			changes := jobMutationAudit(operation, job.OrgID, job.ID)
			if len(job.Stack) > 0 {
				if err := s.advance(ctx, transaction, job, changes); err != nil {
					return err
				}
			}

			progress = node.SubtreeDeleteProgress{
				Deleted: job.Deleted,
				Moved:   job.Moved,
				Done:    len(job.Stack) == 0,
			}
			now := s.nodes.clock.Now()
			if progress.Done {
				job.FinishedAt = now.UTC()
			}

			if err := writeDeleteJob(ctx, transaction, job, now); err != nil {
				return err
			}

			return changes.append(ctx, transaction)
		},
	)
	if err != nil {
		return node.SubtreeDeleteProgress{Deleted: 0, Moved: 0, Done: false}, err
	}

	return progress, nil
}
