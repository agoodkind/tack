package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

func backfillNameIndexPage(
	ctx context.Context,
	database fdb.Database,
	family string,
	cursor string,
	write bool,
	entryFor nameIndexEntry,
) (NameIndexPage, error) {
	operation := "backfill name index of " + family
	var page NameIndexPage
	apply := func(transaction fdb.Transaction) error {
		items, next, err := readNameIndexRecords(ctx, transaction, family, cursor)
		if err != nil {
			return err
		}

		page = NameIndexPage{Scanned: len(items), Missing: 0, Next: next}

		entries := make([][]byte, 0, len(items))
		for _, item := range items {
			entry, err := recordIndexEntry(ctx, item, entryFor)
			if err != nil {
				return err
			}

			if entry != nil {
				entries = append(entries, entry)
			}
		}

		futures := make([]fdb.FutureByteSlice, 0, len(entries))
		for _, entry := range entries {
			futures = append(futures, transaction.Get(fdb.Key(entry)))
		}

		for index, future := range futures {
			stored, err := future.Get()
			if err != nil {
				return searchReadFailure(ctx, "read name index entry", err)
			}

			if stored != nil {
				continue
			}

			page.Missing++
			if write {
				transaction.Set(fdb.Key(entries[index]), []byte{})
			}
		}

		return nil
	}
	var err error
	if write {
		err = runNodeMutation(ctx, database, operation, apply)
	} else {
		err = runNodeReadTransaction(ctx, database, operation, apply)
	}

	if err != nil {
		return NameIndexPage{Scanned: 0, Missing: 0, Next: ""}, err
	}

	return page, nil
}

// readNameIndexRecords reads up to nameIndexBackfillPageSize records of
// family after cursor, across every organization, in key order.
func readNameIndexRecords(
	ctx context.Context,
	transaction fdb.Transaction,
	family string,
	cursor string,
) ([]fdb.KeyValue, string, error) {
	keyRange, err := fdb.PrefixRange(withPrefix(tuple.Tuple{family}.Pack()))
	if err != nil {
		return nil, "", searchReadFailure(ctx, "create "+family+" range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return nil, "", searchReadFailure(ctx, "decode "+family+" cursor", err)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	items, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: nameIndexBackfillPageSize + 1},
	).GetSliceWithError()
	if err != nil {
		return nil, "", searchReadFailure(ctx, "read "+family+" page", err)
	}

	if len(items) <= nameIndexBackfillPageSize {
		return items, "", nil
	}

	items = items[:nameIndexBackfillPageSize]

	return items, base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key), nil
}

// recordIndexEntry decodes the organization and record IDs from one record
// key, (family, orgID, recordID), and returns the record's index entry key.
func recordIndexEntry(
	ctx context.Context,
	item fdb.KeyValue,
	entryFor nameIndexEntry,
) ([]byte, error) {
	values, err := tuple.Unpack(stripPrefix(item.Key))
	if err != nil {
		return nil, searchReadFailure(ctx, "unpack metadata key", err)
	}

	if len(values) != metadataFields {
		wrapped := fmt.Errorf("metadata key has %d %w", len(values), errTupleElementsWant3)
		slog.ErrorContext(ctx, "foundationdb.record_index_entry_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	orgText, orgIsText := values[1].(string)
	recordText, recordIsText := values[2].(string)
	if !orgIsText || !recordIsText {
		return nil, errMetadataKeyIdentifiersAreNotStrings
	}

	orgID, err := uuid.Parse(orgText)
	if err != nil {
		return nil, searchReadFailure(ctx, "parse metadata organization "+orgText, err)
	}

	recordID, err := uuid.Parse(recordText)
	if err != nil {
		return nil, searchReadFailure(ctx, "parse metadata record "+recordText, err)
	}

	return entryFor(orgID, recordID, item.Value)
}
