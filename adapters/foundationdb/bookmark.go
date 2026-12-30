package foundationdb

import (
	"context"
	"strconv"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// CompletePage commits the page checkpoint and any owed replacement copy in
// one FoundationDB transaction.
//
// A mirror failure does not prevent progress after the target index accepts
// the page.
//
//   - The next worker can resume at the saved checkpoint.
func (s *SearchWorkStore) CompletePage(
	ctx context.Context,
	intent searchdomain.WriteIntent,
	cursor string,
	done bool,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.complete_page")(&operationErr)
	operationErr = s.completePage(ctx, intent, cursor, done)

	return operationErr
}

func (s *SearchWorkStore) completePage(
	ctx context.Context,
	intent searchdomain.WriteIntent,
	cursor string,
	done bool,
) error {
	var err error
	work := intent.Work
	page := intent.Page
	if intent.DocumentID != searchdomain.DocumentID(
		work.OrgID,
		work.NodeID,
		page.Revision,
		page.ProjectionVersion,
		page.Ordinal,
	) {
		return searchStorageError(
			ctx,
			"search.work.document_changed",
			"validate completed document identity",
			work.NodeID,
			searchdomain.ErrWorkChanged,
		)
	}

	revision, err := strconv.ParseInt(page.Revision, 10, 64)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.revision_invalid",
			"parse completed page revision",
			work.NodeID,
			err,
		)
	}

	phase := searchdomain.PhasePages
	if done {
		phase = searchdomain.PhaseRefresh
	}

	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if _, err := s.verifyPage(ctx, transaction, work, page, revision); err != nil {
				return err
			}

			if intent.Pending != nil {
				clearPendingWrite(
					transaction,
					work.Class,
					work.OrgID,
					work.NodeID,
					intent.Pending.DocumentID,
					intent.Pending.Index,
				)
			}

			if intent.MirrorMissed != nil {
				if err := scheduleMirrorCopy(
					ctx,
					transaction,
					s.clock.Now().UTC(),
					intent,
					revision,
				); err != nil {
					return err
				}
			}

			return writeSearchRecord(
				ctx,
				transaction,
				searchCursorKey(string(work.Class), work.OrgID, work.NodeID),
				searchProgressRecord{
					Revision:   revision,
					Generation: work.Generation,
					Projection: page.ProjectionVersion,
					Cursor:     cursor,
					Ordinal:    page.Ordinal + 1,
					Phase:      string(phase),
				},
			)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.work.checkpoint_failed",
			"checkpoint completed page",
			work.NodeID,
			err,
		)
	}

	return nil
}
