package foundationdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
)

type pageBatch struct {
	entries []pageEntry
	lastKey fdb.Key
}

func readPageBatchOnce(
	ctx context.Context,
	transaction fdb.ReadTransaction,
	query node.ListQuery,
	keyRange fdb.SelectorRange,
) (pageBatch, error) {
	kvs, err := transaction.GetRange(
		keyRange,
		fdb.RangeOptions{Limit: pageBatchSize},
	).GetSliceWithError()
	if err != nil {
		slog.ErrorContext(ctx, "store.view.list_page_batch_failed", slog.String("err", err.Error()))

		return pageBatch{}, fmt.Errorf("list page %s batch: %w", query.NodeType, err)
	}

	entries := make([]pageEntry, 0, len(kvs))
	for _, kv := range kvs {
		entry, decodeErr := decodePageEntry(ctx, transaction, query, kv)
		if decodeErr != nil {
			return pageBatch{}, decodeErr
		}

		entries = append(entries, entry)
	}

	var lastKey fdb.Key
	if len(kvs) > 0 {
		lastKey = kvs[len(kvs)-1].Key
	}

	return pageBatch{entries: entries, lastKey: lastKey}, nil
}

func decodePageEntry(
	ctx context.Context,
	transaction fdb.ReadTransaction,
	query node.ListQuery,
	entry fdb.KeyValue,
) (pageEntry, error) {
	if query.ByProperty == nil && (query.BySourceRelation != nil || query.ByTargetRelation != nil) {
		return decodeRelationPageEntry(ctx, transaction, query, entry)
	}

	if query.ByProperty == nil {
		var view node.View
		if err := json.Unmarshal(entry.Value, &view); err != nil {
			slog.ErrorContext(
				ctx,
				"store.view.list_page_decode_failed",
				slog.String("err", err.Error()),
			)

			return pageEntry{}, fmt.Errorf("decode view %x: %w", entry.Key, err)
		}

		return pageEntry{id: view.ID, view: &view, key: entry.Key}, nil
	}

	nodeID, err := lastTupleID(ctx, entry.Key)
	if err != nil {
		return pageEntry{}, err
	}

	raw, err := transaction.Get(fdb.Key(nodeViewKey(query.OrgID, query.NodeType, nodeID))).Get()
	if err != nil {
		slog.ErrorContext(
			ctx,
			"store.view.list_page_decode_failed",
			slog.String("err", err.Error()),
		)

		return pageEntry{}, fmt.Errorf("read view %s: %w", nodeID, err)
	}

	if len(raw) == 0 {
		return pageEntry{id: nodeID, view: nil, key: entry.Key}, nil
	}

	var view node.View
	if err := json.Unmarshal(raw, &view); err != nil {
		slog.ErrorContext(
			ctx,
			"store.view.list_page_decode_failed",
			slog.String("err", err.Error()),
		)

		return pageEntry{}, fmt.Errorf("decode view %s: %w", nodeID, err)
	}

	return pageEntry{id: nodeID, view: &view, key: entry.Key}, nil
}

// readPageBatch reads one batch of at most pageBatchSize keys and returns
// the decoded entries plus the last raw key read. For ByProperty scans it
// reads the view for each index entry; for full scans the value is the view.
//
// db.ReadTransact is unavailable here: its closure must return an empty
// interface, and the repo's staticcheck rule refuses a new one. This is that
// retry loop spelled out, over a read transaction.
func (s *ViewStore) readPageBatch(
	ctx context.Context,
	query node.ListQuery,
	keyRange fdb.SelectorRange,
) ([]pageEntry, fdb.Key, error) {
	transaction, transactionErr := s.db.CreateTransaction()
	if transactionErr != nil {
		slog.ErrorContext(
			ctx,
			"store.view.list_page_transaction_failed",
			slog.String("err", transactionErr.Error()),
		)

		return nil, nil, fmt.Errorf(
			"create list page %s transaction: %w",
			query.NodeType,
			transactionErr,
		)
	}
	defer transaction.Cancel()

	for {
		batch, readErr := readPageBatchOnce(ctx, transaction, query, keyRange)
		if readErr == nil {
			return batch.entries, batch.lastKey, nil
		}

		var fdbErr fdb.Error
		if !errors.As(readErr, &fdbErr) {
			return nil, nil, readErr
		}

		if retryErr := transaction.OnError(fdbErr).Get(); retryErr != nil {
			slog.ErrorContext(
				ctx,
				"store.view.list_page_retry_failed",
				slog.String("err", retryErr.Error()),
			)

			return nil, nil, fmt.Errorf("retry list page %s batch: %w", query.NodeType, retryErr)
		}
	}
}
