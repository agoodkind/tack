package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// edgeEnd decodes the node at the other end of one forward or reverse
// relationship key. That node is the fifth tuple element.
func edgeEnd(ctx context.Context, key fdb.Key) (uuid.UUID, error) {
	values, err := tuple.Unpack(stripPrefix(key))
	if err != nil {
		return uuid.Nil, searchReadFailure(ctx, "unpack relationship key", err)
	}

	if len(values) < relationshipFields {
		return uuid.Nil, searchReadFailure(
			ctx,
			"decode relationship key",
			fmt.Errorf("%w %d tuple elements", errRelationshipKeyHas, len(values)),
		)
	}

	text, isText := values[4].(string)
	if !isText {
		return uuid.Nil, searchReadFailure(
			ctx,
			"decode relationship key",
			fmt.Errorf("%w %T, not a string", errRelationshipKeyEndIs, values[4]),
		)
	}

	identifier, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil, searchReadFailure(ctx, "parse relationship key end", err)
	}

	return identifier, nil
}

// edgePage reads one bounded page of the relationship keys under prefix.
// The last tuple element of each key is the node at the other end. The
// cursor is the last key the previous page read.
func (s *RelationshipStore) edgePage(
	ctx context.Context,
	prefix []byte,
	nodeID uuid.UUID,
	cursor string,
	limit int,
) (node.IDPage, error) {
	if limit < 1 || limit > maxRelationshipPage {
		wrapped := fmt.Errorf(
			"%w %s: limit must be between 1 and %d",
			errListEdgesOfNode,
			nodeID,
			maxRelationshipPage,
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"store.relationship.page_invalid",
			slog.String("err", wrapped.Error()),
			slog.String("node_id", nodeID.String()),
		)

		return node.IDPage{}, loggedSearchError{err: wrapped}
	}

	keyRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		return node.IDPage{}, nodeOperationFailure(
			ctx,
			"create relationship range for node "+nodeID.String(),
			err,
		)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return node.IDPage{}, nodeOperationFailure(
				ctx,
				"decode relationship cursor for node "+nodeID.String(),
				decodeErr,
			)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	var items []fdb.KeyValue
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"relationship.edge_page",
		func(tr fdb.Transaction) error {
			var readErr error
			items, readErr = tr.GetRange(
				selection,
				fdb.RangeOptions{Limit: limit + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(
					ctx,
					"read relationship page of node "+nodeID.String(),
					readErr,
				)
			}

			return nil
		},
	)
	if err != nil {
		return node.IDPage{}, err
	}

	done := len(items) <= limit
	if !done {
		items = items[:limit]
	}

	page := node.IDPage{IDs: make([]uuid.UUID, 0, len(items)), NextCursor: "", Done: done}
	for _, item := range items {
		otherID, decodeErr := edgeEnd(ctx, item.Key)
		if decodeErr != nil {
			return node.IDPage{}, decodeErr
		}

		page.IDs = append(page.IDs, otherID)
	}

	if !done && len(items) > 0 {
		page.NextCursor = base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key)
	}

	return page, nil
}
