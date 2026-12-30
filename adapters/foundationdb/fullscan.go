package foundationdb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// StrictScanPage reads at most limit primary node records across all
// organizations in key order after cursor.
//
// In the same transaction, it reads the graph of each record with
// readStrictGraph. The next cursor is empty after the last page.
//
//   - A page can include 3 nodes from A and 2 from B.
func (s *NodeStore) StrictScanPage(
	ctx context.Context,
	cursor string,
	limit int,
) ([]node.StrictRecord, string, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.strict.scan_page")(&operationErr)
	records, next, operationErr := s.strictScanPage(ctx, cursor, limit)

	return records, next, operationErr
}

func readStrictRecords(
	ctx context.Context,
	transaction fdb.Transaction,
	items []fdb.KeyValue,
) ([]node.StrictRecord, error) {
	definitions := map[uuid.UUID][]*node.PropertyDef{}

	records := make([]node.StrictRecord, 0, len(items))
	for _, item := range items {
		var record node.Node
		if err := json.Unmarshal(item.Value, &record); err != nil {
			return nil, searchReadFailure(ctx, "decode a scanned node record", err)
		}

		orgDefinitions, cached := definitions[record.OrgID]
		if !cached {
			var err error
			orgDefinitions, err = readSchemaRecords[node.PropertyDef](
				ctx,
				transaction,
				propertyDefPrefix(record.OrgID),
				"property definitions",
			)
			if err != nil {
				return nil, err
			}

			definitions[record.OrgID] = orgDefinitions
		}

		graph, err := readStrictGraph(ctx, transaction, orgDefinitions, &record)
		if err != nil {
			return nil, err
		}

		records = append(records, node.StrictRecord{Node: &record, Graph: graph})
	}

	return records, nil
}

func (s *NodeStore) strictScanPage(
	ctx context.Context,
	cursor string,
	limit int,
) ([]node.StrictRecord, string, error) {
	var records []node.StrictRecord
	var next string
	var err error
	if limit <= 0 || limit > maxStrictScanNodes {
		slog.ErrorContext(
			ctx,
			"strict.scan_page_failed",
			slog.Int("limit", limit),
			slog.String("err", domain.ErrInvalidArgument.Error()),
		)

		return nil, "", fmt.Errorf(
			"strict scan limit must be between 1 and %d: %w",
			maxStrictScanNodes,
			domain.ErrInvalidArgument,
		)
	}

	var items []fdb.KeyValue
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"read strict scan page",
		func(transaction fdb.Transaction) error {
			keyRange, rangeErr := fdb.PrefixRange(nodeInstancePrefix())
			if rangeErr != nil {
				return searchReadFailure(ctx, "create the strict scan range", rangeErr)
			}

			begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
			if cursor != "" {
				lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
				if decodeErr != nil {
					return searchReadFailure(ctx, "decode the strict scan cursor", decodeErr)
				}

				begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
			}

			selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
			var readErr error
			next = ""
			items, readErr = transaction.GetRange(
				selection,
				fdb.RangeOptions{Limit: limit + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read the strict scan page", readErr)
			}

			if len(items) > limit {
				items = items[:limit]
				next = base64.RawURLEncoding.EncodeToString(items[limit-1].Key)
			}

			records, readErr = readStrictRecords(ctx, transaction, items)

			return readErr
		},
	)
	if err != nil {
		return nil, "", err
	}

	return records, next, nil
}
