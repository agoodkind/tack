package foundationdb

import (
	"context"
	"log/slog"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// checkPendingWrite reads only documentID in work.Target. It returns the
// record as held before its deadline and otherwise clears and returns it as
// expired. It does not read or clear deadlines for another document or
// physical index.
func checkPendingWrite(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	work searchdomain.Work,
	documentID string,
) (pendingWriteCheck, error) {
	none := pendingWriteCheck{held: nil, expired: nil}
	var record searchPendingWriteRecord
	found, err := readSearchRecord(
		ctx,
		transaction,
		searchPendingWriteKey(work.Class, work.OrgID, work.NodeID, documentID, work.Target),
		&record,
	)
	if err != nil || !found {
		return none, err
	}

	pending := record.pending()
	if now.Before(record.Deadline) {
		return pendingWriteCheck{held: &pending, expired: nil}, nil
	}

	clearPendingWrite(transaction, work.Class, work.OrgID, work.NodeID, documentID, work.Target)

	return pendingWriteCheck{held: nil, expired: &pending}, nil
}

// heldMirrorWrite adopts deployed copy state and reads the live and copy
// deadlines for documentID in work.Mirror. It returns the later unexpired
// original record. A resumed live claim writes the serving target and
// schedules the owed copy without clearing the live deadline merely because
// the target differs.
func heldMirrorWrite(
	ctx context.Context,
	transaction fdb.Transaction,
	now time.Time,
	work searchdomain.Work,
	documentID string,
) (*searchdomain.PendingWrite, error) {
	if work.Mirror == "" {
		return nil, nil
	}

	copyWork := work
	copyWork.Class = searchdomain.WorkClassCopy
	if err := adoptPendingWrite(ctx, transaction, copyWork); err != nil {
		return nil, err
	}

	var held *searchdomain.PendingWrite

	for _, class := range []searchdomain.WorkClass{work.Class, searchdomain.WorkClassCopy} {
		var record searchPendingWriteRecord
		found, err := readSearchRecord(
			ctx,
			transaction,
			searchPendingWriteKey(class, work.OrgID, work.NodeID, documentID, work.Mirror),
			&record,
		)
		if err != nil {
			return nil, err
		}

		if !found || !now.Before(record.Deadline) {
			continue
		}

		if held == nil || record.Deadline.After(held.Deadline) {
			pending := record.pending()
			held = &pending
		}
	}

	return held, nil
}

// logExpiredPendingWrite logs an expired pending write after Register clears
// its record and commits. The worker may then send the page again.
// It does not log when pending is nil.
func logExpiredPendingWrite(
	ctx context.Context,
	now time.Time,
	work searchdomain.Work,
	pending *searchdomain.PendingWrite,
) {
	if pending == nil {
		return
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.work.pending_write_expired",
		slog.String("node_id", work.NodeID.String()),
		slog.String("class", string(work.Class)),
		slog.Int64("generation", work.Generation),
		slog.Int64("abandoned_generation", pending.Generation),
		slog.String("document_id", pending.DocumentID),
		slog.String("index", pending.Index),
		slog.Uint64("ordinal", pending.Ordinal),
		slog.Duration("since_abandoned", now.Sub(pending.AbandonedAt)),
	)
}
