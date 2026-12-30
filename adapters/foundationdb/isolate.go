package foundationdb

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// exclusionAdjustedChange returns the change to schedule for one node. An
// excluded node has no page for access work to update, and an access change
// of an excluded node becomes a repair. A deletion clears the node's
// exclusion.
func exclusionAdjustedChange(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	change searchChange,
) (searchChange, error) {
	if change == searchChangeDeletion {
		transaction.Clear(fdb.Key(searchExclusionKey(orgID, nodeID)))

		return change, nil
	}

	if change != searchChangeAccess {
		return change, nil
	}

	encoded, err := transaction.Get(fdb.Key(searchExclusionKey(orgID, nodeID))).Get()
	if err != nil {
		return change, searchReadFailure(ctx, "read search exclusion of node "+nodeID.String(), err)
	}

	if len(encoded) > 0 {
		return searchChangeRepair, nil
	}

	return change, nil
}

// logFailureOutcome logs the work item once when its attempt count equals
// the limit. The log includes the item's generation, index, and failure
// message.
func logFailureOutcome(
	ctx context.Context,
	work searchdomain.Work,
	outcome failureOutcome,
	message string,
) {
	if !outcome.LimitCrossed {
		return
	}

	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.work.attempt_limit_crossed",
		slog.String("err", message),
		slog.String("class", string(work.Class)),
		slog.String("item_id", outcome.ItemID),
		slog.Int64("attempts", outcome.Attempts),
		slog.Int64("generation", work.Generation),
		slog.String("index", work.Target),
	)
}

func logSearchExclusion(ctx context.Context, work searchdomain.Work, reason string) {
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.work.node_excluded",
		slog.String("node_id", work.NodeID.String()),
		slog.String("class", string(work.Class)),
		slog.String("index", work.Target),
		slog.String("reason", reason),
	)
}

// excludeNode clears the claimed work and schedules an exclusion change. The
// change starts an empty content revision and removes the node's live,
// access, and copy work. Its cleanup work retires every page of the node in
// the serving index, and in the replacement index while a replacement
// copies, verifies, or switches. excludeNode clears the recorded access
// keys. The next successful compilation then differs from the recorded
// access, and the access work of that compilation schedules the node's
// dependents. excludeNode records the exclusion last.
func (s *SearchWorkStore) excludeNode(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	record searchWorkRecord,
	reason string,
) error {
	if !work.Excludable() {
		wrapped := fmt.Errorf(
			"%s work of node %s %w",
			work.Class,
			work.NodeID,
			errCannotExcludeTheNode,
		)
		slog.ErrorContext(ctx, "foundationdb.exclude_node_failed", slog.Any("err", wrapped))

		return wrapped
	}

	clearSearchWork(transaction, work, record)

	for _, class := range searchNodeClasses {
		transaction.Clear(fdb.Key(searchErrorKey(string(class), work.OrgID, work.NodeID)))
		transaction.Clear(fdb.Key(searchAttemptKey(string(class), work.OrgID, work.NodeID)))
	}

	now := s.clock.Now().UTC()
	if _, err := scheduleSearchChange(
		ctx,
		transaction,
		now,
		work.OrgID,
		work.NodeID,
		searchChangeExclusion,
	); err != nil {
		return err
	}

	var state searchAccessRecord
	if _, err := readSearchRecord(
		ctx,
		transaction,
		searchAccessKey(work.OrgID, work.NodeID),
		&state,
	); err != nil {
		return err
	}

	state.Access.Keys = []string{}
	state.PagesPending, state.DependentsPending = false, false
	if err := writeSearchRecord(
		ctx,
		transaction,
		searchAccessKey(work.OrgID, work.NodeID),
		state,
	); err != nil {
		return err
	}

	return writeSearchRecord(
		ctx,
		transaction,
		searchExclusionKey(work.OrgID, work.NodeID),
		searchExclusionRecord{
			Class:      string(work.Class),
			Index:      work.Target,
			Reason:     reason,
			ExcludedAt: now,
		},
	)
}
