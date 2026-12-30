package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"

	"goodkind.io/tack/core/domain/node"
)

func getMetadata[Value node.Type | node.PropertyDef](
	ctx context.Context,
	database fdb.Database,
	key []byte,
	record string,
) (*Value, error) {
	var err error
	var encoded []byte
	err = runNodeReadTransaction(
		ctx,
		database,
		"get "+record,
		func(tr fdb.Transaction) error {
			var readErr error
			encoded, readErr = tr.Get(fdb.Key(key)).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read "+record, readErr)
			}

			return nil
		},
	)
	if err != nil || len(encoded) == 0 {
		return nil, err
	}

	var stored Value
	if err := json.Unmarshal(encoded, &stored); err != nil {
		return nil, nodeOperationFailure(ctx, "unmarshal "+record, err)
	}

	return &stored, nil
}

func listMetadata[Value node.Type | node.PropertyDef](
	ctx context.Context,
	database fdb.Database,
	prefix []byte,
	kind string,
) ([]*Value, error) {
	var records []*Value
	prefixRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		return nil, nodeOperationFailure(ctx, "create the "+kind+" range", err)
	}

	var kvs []fdb.KeyValue
	err = runNodeReadTransaction(
		ctx,
		database,
		"list "+kind+"s",
		func(tr fdb.Transaction) error {
			var readErr error
			kvs, readErr = tr.GetRange(prefixRange, fdb.RangeOptions{}).GetSliceWithError()
			if readErr != nil {
				return searchReadFailure(ctx, "read "+kind+"s", readErr)
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	records = make([]*Value, 0, len(kvs))
	for _, kv := range kvs {
		var stored Value
		if err := json.Unmarshal(kv.Value, &stored); err != nil {
			return nil, nodeOperationFailure(ctx, "unmarshal "+kind, err)
		}

		records = append(records, &stored)
	}

	return records, nil
}
