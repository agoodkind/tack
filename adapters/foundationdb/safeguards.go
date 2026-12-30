package foundationdb

import (
	"context"
	"slices"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
)

// requireOneProjection returns ErrContentChanged when an issued ID of the
// page's revision and ordinal uses another projection version.
func requireOneProjection(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	page node.ContentPage,
	revision int64,
) error {
	keyRange, err := fdb.PrefixRange(
		searchIssuedOrdinalPrefix(work.OrgID, work.NodeID, revision, page.Ordinal),
	)
	if err != nil {
		return searchReadFailure(ctx, "create issued ordinal range", err)
	}

	items, err := transaction.GetRange(
		keyRange,
		fdb.RangeOptions{Limit: maxIndexedMatches},
	).GetSliceWithError()
	if err != nil {
		return searchReadFailure(ctx, "read issued ordinal", err)
	}

	for _, item := range items {
		document, decodeErr := decodeIssuedDocument(ctx, item)
		if decodeErr != nil {
			return decodeErr
		}

		if document.Projection != page.ProjectionVersion {
			return node.ErrContentChanged
		}
	}

	return nil
}

// verifyPage requires page to be the next page of the claimed revision and
// returns the node's
// access record.
func (s *SearchWorkStore) verifyPage(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	page node.ContentPage,
	revision int64,
) (searchAccessRecord, error) {
	var access searchAccessRecord
	record, err := s.verifyClaim(ctx, transaction, work)
	if err != nil {
		return access, err
	}

	current, err := readSearchCounter(ctx, transaction, searchRevisionKey(work.OrgID, work.NodeID))
	if err != nil {
		return access, err
	}

	if record.Revision != revision || current != revision {
		return access, searchdomain.ErrWorkChanged
	}

	progress, err := s.readProgress(ctx, transaction, work.Class, record)
	if err != nil {
		return access, err
	}

	if progress.Phase != string(searchdomain.PhasePages) || page.Ordinal != progress.Ordinal {
		return access, searchdomain.ErrWorkChanged
	}

	if progress.Ordinal > 0 && page.ProjectionVersion != progress.Projection {
		return access, searchdomain.ErrWorkChanged
	}

	found, err := readSearchRecord(
		ctx,
		transaction,
		searchAccessKey(work.OrgID, work.NodeID),
		&access,
	)
	if err != nil {
		return access, err
	}

	if !found || !slices.Equal(access.Access.Versions, page.Access.Versions) {
		return access, searchdomain.ErrWorkChanged
	}

	return access, nil
}

func (s *SearchWorkStore) validateRegistration(
	ctx context.Context,
	transaction fdb.Transaction,
	work searchdomain.Work,
	page node.ContentPage,
	revision int64,
) error {
	access, err := s.verifyPage(ctx, transaction, work, page, revision)
	if err != nil {
		return err
	}

	tracked := trackRegisteredAccess(access, page.Access)
	if !samePageTracking(access, tracked) {
		if err := writeSearchRecord(
			ctx,
			transaction,
			searchAccessKey(work.OrgID, work.NodeID),
			tracked,
		); err != nil {
			return err
		}
	}

	if err := requireOneProjection(ctx, transaction, work, page, revision); err != nil {
		return err
	}

	if err := requireActiveProjection(
		ctx,
		transaction,
		work.OrgID,
		page.ProjectionVersion,
	); err != nil {
		return err
	}

	if err := stagePropertyWarnings(ctx, transaction, work, page, revision); err != nil {
		return err
	}

	return nil
}
