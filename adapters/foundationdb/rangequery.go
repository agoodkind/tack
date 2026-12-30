package foundationdb

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

func matchesPageFilters(view *node.View, query node.ListQuery) bool {
	if !matchPropFilters(view, query.PropFilters) {
		return false
	}

	if query.CreatedAfter != nil && view.CreatedAt.Before(*query.CreatedAfter) {
		return false
	}

	if query.CreatedBefore != nil && view.CreatedAt.After(*query.CreatedBefore) {
		return false
	}

	return true
}

func (s *ViewStore) pagePrefix(query node.ListQuery) []byte {
	if query.ByProperty != nil {
		return nodeByPropertyValuePrefix(
			query.OrgID,
			query.NodeType,
			query.ByProperty.PropName,
			encodePropertyValue(query.ByProperty.Value),
		)
	}

	if query.BySourceRelation != nil {
		return relationshipPrefixBySource(
			query.OrgID,
			query.BySourceRelation.NodeID,
			query.BySourceRelation.RelationType,
		)
	}

	if query.ByTargetRelation != nil {
		return relationshipReversePrefixByTarget(
			query.OrgID,
			query.ByTargetRelation.NodeID,
			query.ByTargetRelation.RelationType,
		)
	}

	return nodeViewPrefix(query.OrgID, query.NodeType)
}

func (s *ViewStore) pageBegin(
	ctx context.Context,
	query node.ListQuery,
	prefix []byte,
) (fdb.KeySelector, error) {
	if query.Cursor == "" {
		return fdb.FirstGreaterOrEqual(fdb.Key(prefix)), nil
	}

	if query.ByProperty == nil && (query.BySourceRelation != nil || query.ByTargetRelation != nil) {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(query.Cursor)
		if decodeErr != nil || !bytes.HasPrefix(lastKey, prefix) {
			return fdb.KeySelector{}, nodeOperationFailure(
				ctx,
				"decode relationship list cursor",
				fmt.Errorf(
					"cursor does not identify a key in the requested relationship range: %w",
					domain.ErrInvalidArgument,
				),
			)
		}

		return fdb.FirstGreaterThan(fdb.Key(lastKey)), nil
	}

	lastID, err := node.DecodeCursor(query.Cursor)
	if err != nil {
		slog.ErrorContext(ctx, "store.view.list_page_failed", slog.String("err", err.Error()))

		return fdb.KeySelector{}, fmt.Errorf("list page %s: %w", query.NodeType, err)
	}

	if query.ByProperty != nil {
		key := nodeByPropertyKey(
			query.OrgID,
			query.NodeType,
			query.ByProperty.PropName,
			encodePropertyValue(query.ByProperty.Value),
			lastID,
		)

		return fdb.FirstGreaterThan(fdb.Key(key)), nil
	}

	return fdb.FirstGreaterThan(fdb.Key(nodeViewKey(query.OrgID, query.NodeType, lastID))), nil
}
