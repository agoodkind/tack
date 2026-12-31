package datagen

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

func (r searchRun) alternate(ctx context.Context, drivers []*Driver) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{})
	cursors := make(map[string]struct{})
	ordered := make([]uuid.UUID, 0)
	cursor := ""
	for pageIndex := range maxSearchTraversalPages {
		page, err := callSearch(
			ctx,
			drivers[pageIndex%len(drivers)],
			r.identities(),
			r.token,
			r.entry,
			accessPhrase,
			cursor,
		)
		if err != nil {
			return nil, err
		}
		if len(page.IDs) > r.limits.MaxResults || page.ResponseBytes > r.limits.MaxResponseBytes {
			return nil, loggedError(
				ctx,
				"qa datagen: alternate search page bound",
				fmt.Errorf(
					"page %d returned %d nodes in %d bytes, above %d nodes or %d bytes",
					pageIndex,
					len(page.IDs),
					page.ResponseBytes,
					r.limits.MaxResults,
					r.limits.MaxResponseBytes,
				),
			)
		}
		for _, nodeID := range page.IDs {
			if _, duplicate := seen[nodeID]; duplicate {
				return nil, loggedError(
					ctx,
					"qa datagen: alternate search duplicate",
					fmt.Errorf("node %s returned twice", nodeID),
				)
			}
			seen[nodeID] = struct{}{}
			ordered = append(ordered, nodeID)
		}
		if page.Cursor == "" {
			return ordered, nil
		}
		if _, repeated := cursors[page.Cursor]; repeated {
			return nil, loggedError(
				ctx,
				"qa datagen: alternate search cursor",
				fmt.Errorf("page %d repeated a continuation cursor", pageIndex),
			)
		}
		cursors[page.Cursor] = struct{}{}
		cursor = page.Cursor
	}
	return nil, loggedError(
		ctx,
		"qa datagen: alternate search",
		fmt.Errorf("traversal did not finish within %d pages", maxSearchTraversalPages),
	)
}
