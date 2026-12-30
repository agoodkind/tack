package tools

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

// searchResultViews reads all ranked results with one NodeReader.GetBatch
// call.
func searchResultViews(
	ctx context.Context,
	reader node.Reader,
	results []node.Summary,
) (map[uuid.UUID]*node.View, error) {
	ids := make([]uuid.UUID, 0, len(results))
	for _, result := range results {
		ids = append(ids, result.ID)
	}

	views, err := reader.GetBatch(ctx, ids)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"search.result_read_failed",
			slog.Int("result_count", len(ids)),
			slog.String("err", err.Error()),
		)

		return nil, fmt.Errorf("read %d search result nodes: %w", len(ids), err)
	}

	return views, nil
}

// renderSearchPage renders results in rank order with the ordinary list
// item layout. Each item fits within its service.ResultBytes budget.
func renderSearchPage(
	render *renderCtx,
	page service.SearchPage,
	views map[uuid.UUID]*node.View,
	cursors *SearchCursorCodec,
) (string, error) {
	items := make([]markdownItem, 0, len(page.Results))
	for _, result := range page.Results {
		view := views[result.ID]
		if view == nil {
			continue
		}

		items = append(
			items,
			fitItemToBudget(nodeListItem(render, view), service.ResultBytes(result)),
		)
	}

	nextCursor := ""
	if !page.Complete {
		nextCursor = cursors.Encode(page.SessionID, page.NextVersion)
	}

	data := collectionTemplateData{
		Heading:    "Search results",
		Count:      len(items),
		Noun:       "results",
		Items:      items,
		NextCursor: nextCursor,
	}

	return executeMarkdownTemplate("collection.md.tmpl", data)
}
