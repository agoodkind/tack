package foundationdb

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// nodeTypePageSize limits the number of node types in each ScanTypes page.
const nodeTypePageSize = 100

// ScanTypes reads one bounded page of node types across all organizations
// in key order.
//
// It returns an empty next cursor for the last page.
//
//   - A limit of 10 permits at most 10 types.
func (s *NodeTypeStore) ScanTypes(
	ctx context.Context,
	cursor string,
) ([]*node.Type, string, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.scan")(&operationErr)
	types, next, operationErr := s.scanTypes(ctx, cursor)

	return types, next, operationErr
}

func (s *NodeTypeStore) scanTypes(
	ctx context.Context,
	cursor string,
) ([]*node.Type, string, error) {
	var types []*node.Type
	var next string
	keyRange, err := fdb.PrefixRange(withPrefix(tuple.Tuple{keyNodeTypeDef}.Pack()))
	if err != nil {
		return nil, "", nodeOperationFailure(ctx, "create the node type range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		key, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return nil, "", nodeOperationFailure(ctx, "decode the node type cursor", decodeErr)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(key))
	}

	var items []fdb.KeyValue
	err = runNodeReadTransaction(
		ctx,
		s.db,
		"scan node types",
		func(tr fdb.Transaction) error {
			var readErr error
			selector := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
			items, readErr = tr.GetRange(
				selector,
				fdb.RangeOptions{Limit: nodeTypePageSize + 1},
			).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read node types", readErr)
			}

			return nil
		},
	)
	if err != nil {
		return nil, "", err
	}

	hasMore := len(items) > nodeTypePageSize
	if hasMore {
		items = items[:nodeTypePageSize]
	}

	types = make([]*node.Type, 0, len(items))
	for _, item := range items {
		var nodeType node.Type
		if err := json.Unmarshal(item.Value, &nodeType); err != nil {
			return nil, "", nodeOperationFailure(ctx, "decode a scanned node type", err)
		}

		types = append(types, &nodeType)
	}

	if hasMore {
		next = base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key)
	}

	return types, next, nil
}
