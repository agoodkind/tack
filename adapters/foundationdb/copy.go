package foundationdb

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// maxRebuildScanNodes bounds the nodes one copy scheduling step reads.
const maxRebuildScanNodes = 100

// CopyNextNodes reads the next bounded page of primary node records across
// every organization.
//
// In the same transaction, it schedules one copy item for each node without
// pending live work. The final page marks the scan complete.
//
//   - One page can schedule two nodes for copying.
func (s *SearchRebuildStore) CopyNextNodes(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_rebuild.copy_nodes")(&operationErr)
	operationErr = s.copyNextNodes(ctx, work, read)

	return operationErr
}

// readNodePage reads at most one more than a page of primary node records
// after cursor. The extra record reports whether another page exists.
func readNodePage(
	ctx context.Context,
	transaction fdb.Transaction,
	cursor string,
) ([]fdb.KeyValue, error) {
	keyRange, err := fdb.PrefixRange(nodeInstancePrefix())
	if err != nil {
		return nil, searchReadFailure(ctx, "create node scan range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return nil, searchReadFailure(ctx, "decode node scan cursor", decodeErr)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	items, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: maxRebuildScanNodes + 1},
	).GetSliceWithError()
	if err != nil {
		return nil, searchReadFailure(ctx, "read node scan page", err)
	}

	return items, nil
}

// nodeInstanceIdentity decodes (node_instance, orgID, nodeType, nodeID).
func nodeInstanceIdentity(ctx context.Context, key fdb.Key) (uuid.UUID, uuid.UUID, error) {
	values, err := tuple.Unpack(stripPrefix(key))
	if err != nil {
		return uuid.Nil, uuid.Nil, searchReadFailure(ctx, "unpack node record key", err)
	}

	if len(values) != inspectionNodeFields {
		return uuid.Nil, uuid.Nil, searchReadFailure(
			ctx,
			"decode node record key",
			fmt.Errorf("%w %d tuple values", errNodeRecordKeyHas, len(values)),
		)
	}

	orgText, orgOK := values[1].(string)
	nodeText, nodeOK := values[3].(string)
	orgID, orgErr := uuid.Parse(orgText)
	nodeID, nodeErr := uuid.Parse(nodeText)
	if !orgOK || !nodeOK || orgErr != nil || nodeErr != nil {
		return uuid.Nil, uuid.Nil, searchReadFailure(
			ctx,
			"decode node record key",
			errNodeRecordKeyIdentityIsInvalid,
		)
	}

	return orgID, nodeID, nil
}

func (s *SearchRebuildStore) copyNextNodes(
	ctx context.Context,
	work searchdomain.Work,
	read searchdomain.Rebuild,
) error {
	err := s.rebuildStep(
		ctx,
		work,
		read,
		func(transaction fdb.Transaction, _ searchWorkRecord) error {
			if read.State != searchdomain.RebuildCopying || read.ScanComplete {
				return searchdomain.ErrWorkChanged
			}

			items, err := readNodePage(ctx, transaction, read.ScanCursor)
			if err != nil {
				return err
			}

			now := s.work.clock.Now().UTC()

			for _, item := range items[:min(len(items), maxRebuildScanNodes)] {
				orgID, nodeID, decodeErr := nodeInstanceIdentity(ctx, item.Key)
				if decodeErr != nil {
					return decodeErr
				}

				if scheduleErr := scheduleCopy(
					ctx,
					transaction,
					now,
					orgID,
					nodeID,
				); scheduleErr != nil {
					return scheduleErr
				}
			}

			next := read
			if len(items) > maxRebuildScanNodes {
				next.ScanCursor = base64.RawURLEncoding.EncodeToString(
					items[maxRebuildScanNodes-1].Key,
				)
			} else {
				next.ScanCursor, next.ScanComplete = "", true
			}

			return writeSearchRecord(ctx, transaction, searchRebuildKey(), rebuildRecordFor(next))
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rebuild.copy_failed",
			"schedule replacement copies",
			uuid.Nil,
			err,
		)
	}

	return nil
}
