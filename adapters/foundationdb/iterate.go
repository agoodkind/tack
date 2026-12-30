package foundationdb

import (
	"context"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

const maxSearchScanNodes = 100

// ScanSearch returns at most limit node IDs of orgID in FoundationDB key
// order after cursor.
//
// The cursor excludes keys from the previous page.
//
//   - A limit of 2 permits at most 2 node IDs.
func (s *NodeContentStore) ScanSearch(
	ctx context.Context,
	orgID uuid.UUID,
	cursor string,
	limit int,
) (searchdomain.ScanResult, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_content.scan")(&operationErr)
	scan, operationErr := s.scanSearch(ctx, orgID, cursor, limit)

	return scan, operationErr
}

func (s *NodeContentStore) scanSearch(
	ctx context.Context,
	orgID uuid.UUID,
	cursor string,
	limit int,
) (searchdomain.ScanResult, error) {
	var scan searchdomain.ScanResult
	var err error
	if limit <= 0 || limit > maxSearchScanNodes {
		err := fmt.Errorf("%w %d", errSearchScanLimitMustBeBetween1And, maxSearchScanNodes)

		return scan, contentFailure(
			ctx,
			"search.scan.limit_invalid",
			"validate search scan",
			orgID,
			err,
		)
	}

	keyRange, err := fdb.PrefixRange(nodeInstanceOrgPrefix(orgID))
	if err != nil {
		return scan, contentFailure(
			ctx,
			"search.scan.range_failed",
			"create search scan range",
			orgID,
			err,
		)
	}

	begin, err := searchScanBegin(ctx, orgID, keyRange, cursor)
	if err != nil {
		return scan, err
	}

	var items []fdb.KeyValue
	err = transactSearch(
		ctx,
		s.db,
		func(tr fdb.Transaction) error {
			var readErr error
			selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
			items, readErr = tr.GetRange(
				selection,
				fdb.RangeOptions{Limit: limit + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read search scan page", readErr)
			}

			return nil
		},
	)
	if err != nil {
		return scan, contentFailure(
			ctx,
			"search.scan.read_failed",
			"read search scan page",
			orgID,
			err,
		)
	}

	return decodeSearchScan(ctx, orgID, items, limit)
}
