package foundationdb

import (
	"context"
	"encoding/base64"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// maxAttemptPage bounds the attempt counts one listing read examines.
const maxAttemptPage = 100

// SearchStuckWork reads one page of at most maxAttemptPage attempt counts
// of every work class after cursor.
//
// The page lists each work item with a count at or past searchFailureLimit,
// and the last failure message of that item. An empty cursor starts at the
// first count.
//
//   - A record can report a failed attempt count and its error.
func (s *Stores) SearchStuckWork(
	ctx context.Context,
	cursor string,
) (searchdomain.StuckWorkPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_attempt.list")(&operationErr)
	page, operationErr := s.searchStuckWork(ctx, cursor)

	return page, operationErr
}

// readAttemptItems reads at most one more than a page of attempt counts
// after cursor. The extra count reports whether another page exists.
func readAttemptItems(
	ctx context.Context,
	transaction fdb.Transaction,
	cursor string,
) ([]fdb.KeyValue, error) {
	keyRange, err := fdb.PrefixRange(withPrefix(tuple.Tuple{keySearchAttempt}.Pack()))
	if err != nil {
		return nil, searchReadFailure(ctx, "create search attempt range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return nil, searchReadFailure(ctx, "decode search attempt cursor", decodeErr)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	items, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: maxAttemptPage + 1},
	).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(ctx, "read search attempt page", err)
	}

	return items, nil
}

func (s *Stores) searchStuckWork(
	ctx context.Context,
	cursor string,
) (searchdomain.StuckWorkPage, error) {
	var page searchdomain.StuckWorkPage
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			items, readErr := readAttemptItems(ctx, transaction, cursor)
			if readErr != nil {
				return readErr
			}

			examined := items[:min(len(items), maxAttemptPage)]
			page = searchdomain.StuckWorkPage{
				Work:       []searchdomain.StuckWork{},
				NextCursor: "",
				Done:       len(items) <= maxAttemptPage,
			}

			for _, item := range examined {
				stuck, listed, decodeErr := decodeStuckWork(ctx, transaction, item)
				if decodeErr != nil {
					return decodeErr
				}

				if listed {
					page.Work = append(page.Work, stuck)
				}
			}

			if !page.Done {
				page.NextCursor = base64.RawURLEncoding.EncodeToString(
					examined[len(examined)-1].Key,
				)
			}

			return nil
		},
	)
	if err != nil {
		return page, searchStorageError(
			ctx,
			"search.attempt.list_failed",
			"list search work attempt counts",
			uuid.Nil,
			err,
		)
	}

	return page, nil
}
