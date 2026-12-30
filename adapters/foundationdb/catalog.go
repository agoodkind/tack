package foundationdb

import (
	"context"
	"encoding/base64"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// IndexMetadata writes lookup index entries for one bounded page of the
// organization's property definitions or node types.
//
// It checkpoints the metadata pass. Each definition and type write updates
// these entries. This pass also indexes records that predate the indexes. A
// pass with a projection target adds each record's contribution to the
// target's sum. At the end of the pass, it activates the target if the
// metadata epoch has not changed. Otherwise, it restarts the metadata pass.
//
//   - The key task can gain an entry for its type ID.
func (s *SearchWorkStore) IndexMetadata(ctx context.Context, work searchdomain.Work) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.search_work.index_metadata")(&operationErr)
	operationErr = s.indexMetadata(ctx, work)

	return operationErr
}

func readMetadataPage(
	ctx context.Context,
	transaction fdb.Transaction,
	prefix []byte,
	cursor string,
) ([]fdb.KeyValue, bool, error) {
	keyRange, err := fdb.PrefixRange(prefix)
	if err != nil {
		return nil, false, searchReadFailure(ctx, "create metadata range", err)
	}

	begin := fdb.FirstGreaterOrEqual(keyRange.Begin)
	if cursor != "" {
		lastKey, decodeErr := base64.RawURLEncoding.DecodeString(cursor)
		if decodeErr != nil {
			return nil, false, searchReadFailure(ctx, "decode metadata cursor", decodeErr)
		}

		begin = fdb.FirstGreaterThan(fdb.Key(lastKey))
	}

	selection := fdb.SelectorRange{Begin: begin, End: fdb.FirstGreaterOrEqual(keyRange.End)}
	items, err := transaction.GetRange(
		selection,
		fdb.RangeOptions{Limit: maxSearchScanNodes + 1},
	).GetSliceWithError()
	if err != nil {
		return nil, false, searchReadFailure(ctx, "read metadata page", err)
	}

	if len(items) > maxSearchScanNodes {
		return items[:maxSearchScanNodes], false, nil
	}

	return items, true, nil
}

// indexMetadataRecord writes the lookup index entry of one stored record
// and returns the record's projection contribution.
func indexMetadataRecord(
	ctx context.Context,
	transaction fdb.Transaction,
	orgID uuid.UUID,
	phase string,
	encoded []byte,
) ([]byte, error) {
	if phase == scanDefinitions {
		var definition node.PropertyDef
		if err := json.Unmarshal(encoded, &definition); err != nil {
			return nil, searchReadFailure(ctx, "decode property definition", err)
		}

		transaction.Set(
			fdb.Key(propertyDefByNameKey(orgID, definition.Name, definition.ID)),
			[]byte{},
		)

		return definitionContribution(ctx, &definition)
	}

	var kind node.Type
	if err := json.Unmarshal(encoded, &kind); err != nil {
		return nil, searchReadFailure(ctx, "decode node type", err)
	}

	if kind.TypeKey != "" {
		transaction.Set(fdb.Key(nodeTypeByKeyKey(orgID, kind.TypeKey, kind.ID)), []byte{})
	}

	return typeContribution(ctx, &kind)
}

func (s *SearchWorkStore) indexMetadata(ctx context.Context, work searchdomain.Work) error {
	err := transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			if _, err := s.verifyClaim(ctx, transaction, work); err != nil {
				return err
			}

			state, found, err := readScanState(ctx, transaction, work.OrgID)
			if err != nil || !found {
				return claimMismatch(err)
			}

			var prefix []byte
			switch state.Phase {
			case scanDefinitions:
				prefix = propertyDefPrefix(work.OrgID)
			case scanTypes:
				prefix = nodeTypeDefPrefix(work.OrgID)
			default:
				return searchdomain.ErrWorkChanged
			}

			items, done, err := readMetadataPage(ctx, transaction, prefix, state.Cursor)
			if err != nil {
				return err
			}

			for _, item := range items {
				contribution, err := indexMetadataRecord(
					ctx,
					transaction,
					work.OrgID,
					state.Phase,
					item.Value,
				)
				if err != nil {
					return err
				}

				if err := addTargetContribution(ctx, state.Projection, contribution); err != nil {
					return err
				}
			}

			state.Cursor = ""
			switch {
			case !done:
				state.Cursor = base64.RawURLEncoding.EncodeToString(items[len(items)-1].Key)
			case state.Phase == scanDefinitions:
				state.Phase = scanTypes
			default:
				if err := finishMetadataPass(ctx, transaction, work.OrgID, &state); err != nil {
					return err
				}
			}

			return writeSearchRecord(
				ctx,
				transaction,
				searchCursorKey(string(work.Class), work.OrgID, uuid.Nil),
				state,
			)
		},
	)
	if err != nil {
		return searchStorageError(
			ctx,
			"search.rescan.metadata_failed",
			"index metadata of organization "+work.OrgID.String(),
			work.NodeID,
			err,
		)
	}

	return nil
}
