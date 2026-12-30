package foundationdb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

func searchStorageError(
	ctx context.Context,
	event string,
	operation string,
	nodeID uuid.UUID,
	err error,
) error {
	if errors.Is(err, searchdomain.ErrWorkChanged) ||
		errors.Is(err, searchdomain.ErrNoServingIndex) {
		return err
	}

	if searchFailureWasLogged(err) {
		return err
	}

	wrapped := fmt.Errorf("%s: %w", operation, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		event,
		slog.String("err", wrapped.Error()),
		slog.String("node_id", nodeID.String()),
	)

	return loggedSearchError{err: wrapped}
}

// pendingBuckets returns each bucket of class that has an age key and the
// part of its first age key after the bucket prefix. It first calls
// [classHasAgeKey] in the same transaction. If the class does not have an
// age key, it returns an empty list without probing buckets. Otherwise, it
// issues one key selector per bucket across all 256 buckets. Every read in
// the transaction uses a snapshot read. Snapshot reads do not add read
// conflict ranges.
func (s *SearchWorkStore) pendingBuckets(
	ctx context.Context,
	class searchdomain.WorkClass,
) ([]pendingBucket, error) {
	pending := make([]pendingBucket, 0, searchWorkBuckets)
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			pending = pending[:0]
			classPending, probeErr := classHasAgeKey(ctx, transaction, class)
			if probeErr != nil || !classPending {
				return probeErr
			}

			firstKeys := make([]fdb.FutureKey, searchWorkBuckets)
			prefixes := make([]int, searchWorkBuckets)

			ends := make([]fdb.Key, searchWorkBuckets)
			for bucket := range searchWorkBuckets {
				prefix := searchAgePrefix(string(class), bucket)
				keyRange, err := fdb.PrefixRange(prefix)
				if err != nil {
					return searchReadFailure(ctx, "create search age range", err)
				}

				firstKeys[bucket] = transaction.Snapshot().GetKey(
					fdb.FirstGreaterOrEqual(keyRange.Begin),
				)
				prefixes[bucket] = len(prefix)
				ends[bucket] = keyRange.End.FDBKey()
			}

			for bucket, firstKey := range firstKeys {
				key, err := firstKey.Get()
				if err != nil {
					return searchReadFailure(ctx, "probe search age bucket", err)
				}

				if bytes.Compare(key, ends[bucket]) < 0 {
					pending = append(
						pending,
						pendingBucket{bucket: bucket, oldest: key[prefixes[bucket]:]},
					)
				}
			}

			return nil
		},
	)
	if err != nil {
		return nil, searchStorageError(
			ctx,
			"search.work.probe_failed",
			"probe search work buckets of class "+string(class),
			uuid.Nil,
			err,
		)
	}

	return pending, nil
}
