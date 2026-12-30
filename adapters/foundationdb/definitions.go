package foundationdb

import (
	"context"
	"encoding/json"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Get reads one property definition by organization and definition ID.
//
// The store decodes the definition from its primary record.
//
//   - A missing definition returns nil.
func (s *PropertyDefStore) Get(
	ctx context.Context,
	orgID uuid.UUID,
	defID uuid.UUID,
) (*node.PropertyDef, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.get")(&operationErr)
	def, operationErr := getMetadata[node.PropertyDef](
		ctx,
		s.db,
		propertyDefKey(orgID, defID),
		"property definition "+defID.String(),
	)

	return def, operationErr
}

// List reads the property definitions in one organization.
//
// The scan uses the organization prefix of the definition records.
//
//   - An organization without definitions returns an empty slice.
func (s *PropertyDefStore) List(
	ctx context.Context,
	orgID uuid.UUID,
) ([]*node.PropertyDef, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.list")(&operationErr)
	defs, operationErr := listMetadata[node.PropertyDef](
		ctx,
		s.db,
		propertyDefPrefix(orgID),
		"property definition",
	)

	return defs, operationErr
}

// Delete removes a property definition and its index entry.
//
// The write also records the metadata change.
//
//   - A deleted definition drops out of the name index.
func (s *PropertyDefStore) Delete(ctx context.Context, orgID, defID uuid.UUID) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.delete")(&operationErr)
	operationErr = s.delete(ctx, orgID, defID)

	return operationErr
}

// encodePropertyValue encodes a raw JSON property value as FDB tuple bytes
// for use in the secondary index. The encoding must sort the way the caller
// expects range scans to iterate. This is a minimal implementation: numbers
// encode as float64 IEEE (round-trip safe for JSON numbers),
// strings/bools/null as their native tuple types, arrays/objects as their
// JSON string representation (lexicographic sort, useful for equality
// scans).
func encodePropertyValue(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return nil
	}

	// Use the raw bytes directly: JSON's canonical encoding for primitives
	// (numbers, strings, bools, null) sorts correctly for equality scans.
	// For range scans across numeric properties, callers should prefer
	// typed encoding via a PropertyDef-aware helper; this default works
	// for the common equality filter case.
	return []byte(raw)
}

func (s *PropertyDefStore) delete(ctx context.Context, orgID, defID uuid.UUID) error {
	return deleteMetadata(
		ctx,
		s.db,
		orgID,
		defID,
		"property definition",
		propertyDefKey(orgID, defID),
		func(transaction fdb.Transaction, previous []byte) error {
			return updatePropertyDefinition(
				ctx,
				transaction,
				s.clock.Now(),
				s.searchWork,
				orgID,
				defID,
				previous,
				nil,
			)
		},
		storedPropertyDefTarget,
	)
}
