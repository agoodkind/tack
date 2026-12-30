package foundationdb

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/internal/domain/node"
)

// forEachViewBatch steps through bounded readPageBatch transactions in key
// order, delivering each matching view to emit until all pages finish or emit
// returns false.
func (s *ViewStore) forEachViewBatch(
	ctx context.Context,
	query node.NodeListQuery,
	emit func(view *node.NodeView) bool,
) error {
	prefix := s.pagePrefix(query)
	prefixRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		slog.ErrorContext(ctx, "store.view.scan_failed", slog.String("err", err.Error()))

		return fmt.Errorf("create view range %s: %w", query.NodeType, err)
	}

	begin := fdb.FirstGreaterOrEqual(prefixRange.Begin)
	end := fdb.FirstGreaterOrEqual(prefixRange.End)

	for {
		entries, lastKey, readErr := s.readPageBatch(
			ctx,
			query,
			fdb.SelectorRange{Begin: begin, End: end},
		)
		if readErr != nil {
			return readErr
		}

		for _, entry := range entries {
			if entry.view == nil || !matchesPageFilters(entry.view, query) {
				continue
			}

			if !emit(entry.view) {
				return nil
			}
		}

		if len(entries) < pageBatchSize {
			return nil
		}

		begin = fdb.FirstGreaterThan(lastKey)
	}
}

func matchPropFilters(view *node.NodeView, filters []node.PropertyMatch) bool {
	for _, filter := range filters {
		got, found := view.Props[filter.PropName]
		if !found {
			return false
		}

		if !bytes.Equal(got, filter.Value) {
			return false
		}
	}

	return true
}
