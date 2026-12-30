package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// nameIndexBackfillPageSize bounds the metadata records that one backfill
// transaction reads.
const nameIndexBackfillPageSize = 100

// NameIndexPage reports one backfill page of a metadata name index. Scanned
// counts the records the page read. Missing counts the records without an
// index entry, which the page writes when the caller asks it to. Next is the
// cursor of the following page, or empty after the last page.
type NameIndexPage struct {
	Scanned int
	Missing int
	Next    string
}

// BackfillNameIndex reads one page of node types of every organization
// after cursor and finds the node types without a type-key index entry.
//
// When write is true, the same transaction writes each missing entry.
//
//   - An empty cursor starts the first page.
func (s *NodeTypeStore) BackfillNameIndex(
	ctx context.Context,
	cursor string,
	write bool,
) (NameIndexPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.backfill_name_index")(&operationErr)
	page, operationErr := s.backfillNameIndex(ctx, cursor, write)

	return page, operationErr
}

// BackfillNameIndex reads one page of property definitions of every
// organization after cursor and finds the definitions without a
// property-name index entry.
//
// When write is true, the same transaction writes each missing entry.
//
//   - An empty cursor starts the first page.
func (s *PropertyDefStore) BackfillNameIndex(
	ctx context.Context,
	cursor string,
	write bool,
) (NameIndexPage, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.backfill_name_index")(&operationErr)
	page, operationErr := s.backfillNameIndex(ctx, cursor, write)

	return page, operationErr
}

// nameIndexEntry returns the index entry key of one stored record, or nil
// when the record has no entry.
type nameIndexEntry func(orgID, recordID uuid.UUID, encoded []byte) ([]byte, error)

func (s *NodeTypeStore) backfillNameIndex(
	ctx context.Context,
	cursor string,
	write bool,
) (NameIndexPage, error) {
	return backfillNameIndexPage(
		ctx,
		s.db,
		keyNodeTypeDef,
		cursor,
		write,
		func(orgID, typeID uuid.UUID, encoded []byte) ([]byte, error) {
			var kind node.Type
			if err := json.Unmarshal(encoded, &kind); err != nil {
				return nil, searchReadFailure(ctx, "decode node type "+typeID.String(), err)
			}

			if kind.TypeKey == "" {
				return nil, nil
			}

			return nodeTypeByKeyKey(orgID, kind.TypeKey, typeID), nil
		},
	)
}

func (s *PropertyDefStore) backfillNameIndex(
	ctx context.Context,
	cursor string,
	write bool,
) (NameIndexPage, error) {
	return backfillNameIndexPage(
		ctx,
		s.db,
		keyPropertyDef,
		cursor,
		write,
		func(orgID, definitionID uuid.UUID, encoded []byte) ([]byte, error) {
			var definition node.PropertyDef
			if err := json.Unmarshal(encoded, &definition); err != nil {
				return nil, searchReadFailure(
					ctx,
					"decode property definition "+definitionID.String(),
					err,
				)
			}

			return propertyDefByNameKey(orgID, definition.Name, definitionID), nil
		},
	)
}
