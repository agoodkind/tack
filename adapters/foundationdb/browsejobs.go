package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// SubtreeDelete reads one job record.
//
// A missing record returns nil.
//
//   - A missing job returns nil.
func (s *NodeDeleteStore) SubtreeDelete(
	ctx context.Context,
	jobID uuid.UUID,
) (*node.SubtreeDeleteJob, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.subtree_delete_read")(&operationErr)
	job, operationErr := s.subtreeDelete(ctx, jobID)

	return job, operationErr
}

// ClearSubtreeDelete removes the record of one finished job.
//
// A running job keeps its record.
//
//   - A running job retains its stack.
func (s *NodeDeleteStore) ClearSubtreeDelete(ctx context.Context, jobID uuid.UUID) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.subtree_delete_clear")(&operationErr)
	operationErr = s.clearSubtreeDelete(ctx, jobID)

	return operationErr
}

// SubtreeDeletes reads at most limit job records after the job ID after, in
// job ID order.
//
// Passing [uuid.Nil] as after starts the page at the first job.
//
//   - A limit of 5 returns at most 5 jobs.
func (s *NodeDeleteStore) SubtreeDeletes(
	ctx context.Context,
	after uuid.UUID,
	limit int,
) ([]*node.SubtreeDeleteJob, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node.subtree_delete_list")(&operationErr)
	jobs, operationErr := s.subtreeDeletes(ctx, after, limit)

	return jobs, operationErr
}

func (s *NodeDeleteStore) subtreeDelete(
	ctx context.Context,
	jobID uuid.UUID,
) (*node.SubtreeDeleteJob, error) {
	var job *node.SubtreeDeleteJob
	err := runNodeReadTransaction(
		ctx,
		s.nodes.db,
		"read subtree delete job "+jobID.String(),
		func(tr fdb.Transaction) error {
			var readErr error
			job, readErr = readDeleteJob(ctx, tr, jobID)

			return readErr
		},
	)
	if err != nil {
		return nil, err
	}

	return job, nil
}

func (s *NodeDeleteStore) clearSubtreeDelete(ctx context.Context, jobID uuid.UUID) error {
	return runNodeMutation(
		ctx,
		s.nodes.db,
		"clear subtree delete job "+jobID.String(),
		func(transaction fdb.Transaction) error {
			job, readErr := readDeleteJob(ctx, transaction, jobID)
			if readErr != nil || job == nil || !job.Finished() {
				return readErr
			}

			transaction.Clear(fdb.Key(nodeDeleteJobKey(jobID)))

			return nil
		},
	)
}

func (s *NodeDeleteStore) subtreeDeletes(
	ctx context.Context,
	after uuid.UUID,
	limit int,
) ([]*node.SubtreeDeleteJob, error) {
	var jobs []*node.SubtreeDeleteJob
	var err error
	if limit < 1 || limit > maxSubtreeDeleteJobPage {
		wrapped := fmt.Errorf(
			"%w %d",
			errListSubtreeDeleteJobsLimitMustBeBetween1And,
			maxSubtreeDeleteJobPage,
		)
		slog.ErrorContext(
			ctx,
			"node.subtree_delete.list_failed",
			slog.String("err", wrapped.Error()),
		)

		return nil, wrapped
	}

	keyRange, err := fdb.PrefixRange(nodeDeleteJobPrefix())
	if err != nil {
		return nil, nodeOperationFailure(ctx, "create subtree delete job range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if after != uuid.Nil {
		begin = fdb.FirstGreaterThan(fdb.Key(nodeDeleteJobKey(after)))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	var items []fdb.KeyValue
	err = runNodeReadTransaction(
		ctx,
		s.nodes.db,
		"list subtree delete jobs",
		func(tr fdb.Transaction) error {
			var readErr error
			items, readErr = tr.GetRange(
				selection,
				fdb.RangeOptions{Limit: limit},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read subtree delete jobs", readErr)
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	jobs = make([]*node.SubtreeDeleteJob, 0, len(items))
	for _, item := range items {
		job, decodeErr := decodeDeleteJob(ctx, item.Value)
		if decodeErr != nil {
			return nil, decodeErr
		}

		jobs = append(jobs, job)
	}

	return jobs, nil
}
