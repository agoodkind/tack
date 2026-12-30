package foundationdb

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

func scanPrefix(transaction fdb.ReadTransaction, family string) ([]fdb.KeyValue, error) {
	prefix := withPrefix(tuple.Tuple{family}.Pack())
	keyRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		wrapped := fmt.Errorf("prefix %s: %w", family, err)
		slog.Error("foundationdb.scan_prefix_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	rows, err := transaction.GetRange(keyRange, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		wrapped := fmt.Errorf("scan %s: %w", family, err)
		slog.Error("foundationdb.scan_prefix_failed", slog.Any("err", wrapped))

		return nil, wrapped
	}

	return rows, nil
}

func asString(fields tuple.Tuple, index int) string {
	text, _ := fields[index].(string)

	return text
}

func parseUUID(fields tuple.Tuple, index int) uuid.UUID {
	id, err := uuid.Parse(asString(fields, index))
	if err != nil {
		return uuid.Nil
	}

	return id
}

func encodedValueBytes(fields tuple.Tuple, index int) []byte {
	raw, ok := fields[index].([]byte)
	if !ok {
		return nil
	}

	copied := make([]byte, len(raw))
	copy(copied, raw)

	return copied
}

func rowKey(parts ...string) string {
	return strings.Join(parts, "\x00")
}
