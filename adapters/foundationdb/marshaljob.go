package foundationdb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

// readDeleteJob reads one job record inside tr. A missing record returns
// nil.
func readDeleteJob(
	ctx context.Context,
	tr fdb.Transaction,
	jobID uuid.UUID,
) (*node.SubtreeDeleteJob, error) {
	encoded, err := tr.Get(fdb.Key(nodeDeleteJobKey(jobID))).Get()
	if err != nil {
		return nil, searchReadFailure(ctx, "read subtree delete job "+jobID.String(), err)
	}

	if len(encoded) == 0 {
		return nil, nil
	}

	return decodeDeleteJob(ctx, encoded)
}

// writeDeleteJob stamps job with now and stores its record inside tr.
func writeDeleteJob(
	ctx context.Context,
	transaction fdb.Transaction,
	job *node.SubtreeDeleteJob,
	now time.Time,
) error {
	job.UpdatedAt = now.UTC()
	encoded, err := json.Marshal(job)
	if err != nil {
		return nodeOperationFailure(ctx, "encode subtree delete job "+job.ID.String(), err)
	}

	transaction.Set(fdb.Key(nodeDeleteJobKey(job.ID)), encoded)

	return nil
}

func decodeDeleteJob(ctx context.Context, encoded []byte) (*node.SubtreeDeleteJob, error) {
	var job node.SubtreeDeleteJob
	if err := json.Unmarshal(encoded, &job); err != nil {
		return nil, nodeOperationFailure(ctx, "decode subtree delete job", err)
	}

	return &job, nil
}
