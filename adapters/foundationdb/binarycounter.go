package foundationdb

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"goodkind.io/tack/core/telemetry"
)

// readSearchCounter reads one tuple-encoded counter. An absent key reads
// zero.
func readSearchCounter(ctx context.Context, tr fdb.Transaction, key []byte) (int64, error) {
	encoded, err := tr.Get(fdb.Key(key)).Get()
	if err != nil {
		return 0, searchReadFailure(ctx, "read search counter", err)
	}

	if len(encoded) == 0 {
		return 0, nil
	}

	return unpackCounter(ctx, encoded)
}

// unpackCounter decodes one nonempty tuple-encoded counter value.
func unpackCounter(ctx context.Context, encoded []byte) (int64, error) {
	values, err := tuple.Unpack(encoded)
	if err != nil {
		return 0, searchReadFailure(ctx, "decode search counter", err)
	}

	if len(values) != 1 {
		return 0, searchReadFailure(
			ctx,
			"decode search counter",
			fmt.Errorf("%w %d values", errCounterHas, len(values)),
		)
	}

	value, ok := values[0].(int64)
	if !ok || value < 0 {
		return 0, searchReadFailure(
			ctx,
			"decode search counter",
			fmt.Errorf("counter value %v %w", values[0], errIsNotANonnegativeInteger),
		)
	}

	return value, nil
}

func writeSearchCounter(tr fdb.Transaction, key []byte, value int64) {
	tr.Set(fdb.Key(key), tuple.Tuple{value}.Pack())
}

// incrementSearchCounter reads, increments, and writes one counter.
func incrementSearchCounter(
	ctx context.Context,
	transaction fdb.Transaction,
	key []byte,
) (int64, error) {
	current, err := readSearchCounter(ctx, transaction, key)
	if err != nil {
		return 0, err
	}

	if current == math.MaxInt64 {
		wrapped := fmt.Errorf("%w %d", errSearchCounterOverflowsAt, current)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.counter.overflow",
			slog.String("err", wrapped.Error()),
		)

		return 0, loggedSearchError{err: wrapped}
	}

	writeSearchCounter(transaction, key, current+1)

	return current + 1, nil
}
