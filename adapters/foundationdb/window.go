package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// pageBatchSize bounds each FDB range read so one transaction stays well
// under the 5 second and 10 MB limits.
const pageBatchSize = 256

type pageEntry struct {
	id   uuid.UUID
	view *node.View
	key  fdb.Key
}

// ListPage reads batches in key order until it has q.Limit matching views
// plus one more, which proves another page exists.
//
// The extra match remains available on the next page.
//
//   - A page of 3 matches can include a continuation cursor.
func (s *ViewStore) ListPage(
	ctx context.Context,
	q node.ListQuery,
) (node.Page, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.view.list_page")(&operationErr)
	page, operationErr := s.listPage(ctx, q)

	return page, operationErr
}

func (s *ViewStore) listPage(
	ctx context.Context,
	query node.ListQuery,
) (node.Page, error) {
	var err error
	if query.Limit <= 0 {
		slog.ErrorContext(
			ctx,
			"store.view.list_page_failed",
			slog.String("err", "limit must be positive"),
		)

		return node.Page{}, fmt.Errorf(
			"list page %s: limit must be positive: %w",
			query.NodeType,
			domain.ErrInvalidArgument,
		)
	}

	prefix := s.pagePrefix(query)
	begin, err := s.pageBegin(ctx, query, prefix)
	if err != nil {
		return node.Page{}, err
	}

	prefixRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		slog.ErrorContext(ctx, "store.view.list_page_failed", slog.String("err", err.Error()))

		return node.Page{}, fmt.Errorf("list page %s: %w", query.NodeType, err)
	}

	end := fdb.FirstGreaterOrEqual(prefixRange.End)

	matched := make([]*node.View, 0, query.Limit+1)
	nextCursor := ""

	for len(matched) <= query.Limit {
		entries, lastKey, readErr := s.readPageBatch(
			ctx,
			query,
			fdb.SelectorRange{Begin: begin, End: end},
		)
		if readErr != nil {
			return node.Page{}, readErr
		}

		for _, entry := range entries {
			if entry.view != nil && matchesPageFilters(entry.view, query) {
				matched = append(matched, entry.view)
				if len(matched) == query.Limit {
					nextCursor = node.EncodeCursor(entry.id)
					if query.ByProperty == nil &&
						(query.BySourceRelation != nil || query.ByTargetRelation != nil) {
						nextCursor = base64.RawURLEncoding.EncodeToString(entry.key)
					}
				}
			}

			if len(matched) > query.Limit {
				break
			}
		}

		if len(entries) < pageBatchSize {
			break
		}

		begin = fdb.FirstGreaterThan(lastKey)
	}

	if len(matched) <= query.Limit {
		return node.Page{Views: matched, NextCursor: ""}, nil
	}

	views := matched[:query.Limit]

	return node.Page{Views: views, NextCursor: nextCursor}, nil
}
