package foundationdb

import (
	"context"
	"errors"
	"strconv"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// Register verifies one page against the claim and the stored checkpoint
// and records its document ID before the OpenSearch write.
//
// The verification checks the desired generation, owner, lease, serving
// index, revision, projection version, access generation, write versions,
// and ordinal. Each registration writes a new issued key that includes the
// projection version and never replaces an issued ID. Register returns
// ErrContentChanged when an earlier owner registered the same ordinal of
// this revision under another projection. The worker then schedules a new
// revision, and cleanup retires every issued ID of the older revision.
// While the node's access record tracks page access, the same transaction
// records the page's access there. Register adopts and selects pending
// deadlines in this transaction. intent.Pending applies to work.Target.
// intent.MirrorMissed applies to work.Mirror and retains the later live or
// copy deadline.
//
//   - A stale claim cannot register another page.
func (s *SearchWorkStore) Register(
	ctx context.Context,
	work searchdomain.Work,
	page node.ContentPage,
) (searchdomain.WriteIntent, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.register")(&operationErr)
	intent, operationErr := s.register(ctx, work, page)

	return intent, operationErr
}

func (s *SearchWorkStore) register(
	ctx context.Context,
	work searchdomain.Work,
	page node.ContentPage,
) (searchdomain.WriteIntent, error) {
	var intent searchdomain.WriteIntent
	var err error
	revision, err := registrationRevision(ctx, work, page)
	if err != nil {
		return intent, err
	}

	documentID := searchdomain.DocumentID(
		work.OrgID,
		work.NodeID,
		page.Revision,
		page.ProjectionVersion,
		page.Ordinal,
	)
	now := s.clock.Now()
	var pending pendingWriteCheck
	var mirrorHeld *searchdomain.PendingWrite
	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if err := s.validateRegistration(ctx, transaction, work, page, revision); err != nil {
				return err
			}

			if err := adoptPendingWrite(ctx, transaction, work); err != nil {
				return err
			}

			if pending, err = checkPendingWrite(
				ctx,
				transaction,
				now,
				work,
				documentID,
			); err != nil {
				return err
			}

			if mirrorHeld, err = heldMirrorWrite(
				ctx,
				transaction,
				now,
				work,
				documentID,
			); err != nil {
				return err
			}

			transaction.Set(
				fdb.Key(
					searchIssuedKey(
						work.OrgID,
						work.NodeID,
						revision,
						page.Ordinal,
						page.ProjectionVersion,
					),
				),
				[]byte(documentID),
			)

			return nil
		},
	)
	if errors.Is(err, node.ErrContentChanged) {
		return intent, err
	}

	if err != nil {
		return intent, searchStorageError(
			ctx,
			"search.work.register_failed",
			"register page intent",
			work.NodeID,
			err,
		)
	}

	logExpiredPendingWrite(ctx, now, work, pending.expired)

	return searchdomain.WriteIntent{
		Work:         work,
		Page:         page,
		DocumentID:   documentID,
		Pending:      pending.held,
		MirrorMissed: mirrorHeld,
	}, nil
}

func registrationRevision(
	ctx context.Context,
	work searchdomain.Work,
	page node.ContentPage,
) (int64, error) {
	if pageErr := searchdomain.ValidatePage(work, page); pageErr != nil {
		return 0, searchStorageError(
			ctx,
			"search.work.page_invalid",
			"validate page intent",
			work.NodeID,
			pageErr,
		)
	}

	revision, parseErr := strconv.ParseInt(page.Revision, 10, 64)
	if parseErr != nil {
		return 0, searchStorageError(
			ctx,
			"search.work.revision_invalid",
			"parse page revision",
			work.NodeID,
			parseErr,
		)
	}

	return revision, nil
}
