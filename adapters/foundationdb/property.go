package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// PropertyDefStore implements node.PropertyDefRepository using FoundationDB.
// When searchWork is true, a definition write requests a search rescan
// stamped by the clock.
type PropertyDefStore struct {
	db         fdb.Database
	clock      clock.Clock
	searchWork bool
}

// NewPropertyDefStore creates the property definition store.
//
// It requests no search rescan until [Stores.EnableSearchWork] runs.
//
//   - The store can record a definition before search starts.
func NewPropertyDefStore(db fdb.Database, source clock.Clock) *PropertyDefStore {
	return &PropertyDefStore{db: db, clock: source, searchWork: false}
}

// Set stores def and its name index entry.
//
// It increments the organization's metadata epoch when the stored record
// changes, and it updates the projection digest when the definition's
// identity, name, or declaration changes. When search work is enabled, that
// declaration change also requests a content rescan. Set accepts a new
// definition without a search declaration when
// node.EffectiveSearchProjection returns a projection for it. If that call
// returns an error, Set refuses the definition and does not store it. Set
// also accepts a nil declaration on an existing record.
//
//   - A definition for "priority" gains a name index entry.
func (s *PropertyDefStore) Set(ctx context.Context, def *node.PropertyDef) error {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.property_def.set")(&operationErr)
	operationErr = s.set(ctx, def)

	return operationErr
}

// undeclaredDefinitionError reports Set's refusal to store a new definition
// without a search declaration when node.EffectiveSearchProjection fails.
// The message includes the definition name, ID, and organization. Set's
// deferred telemetry.FDBOp logs the error once. Unwrap returns
// node.ErrInvalidSearchProjection.
type undeclaredDefinitionError struct {
	definition *node.PropertyDef
}

func (e undeclaredDefinitionError) Error() string {
	return fmt.Sprintf(
		"store property definition %q (%s) in org %s: "+
			"requires a search declaration for a type without a default projection: %v",
		e.definition.Name,
		e.definition.ID,
		e.definition.OrgID,
		node.ErrInvalidSearchProjection,
	)
}

// Unwrap lets callers match node.ErrInvalidSearchProjection.
//
// The caller can distinguish a validation failure from a storage error.
//
//   - A missing projection yields node.ErrInvalidSearchProjection.
func (e undeclaredDefinitionError) Unwrap() error { return node.ErrInvalidSearchProjection }

// unindexedReferenceError reports the rejection of a UUID reference
// definition that does not set Indexed. The deferred telemetry.FDBOp in Set
// logs the error once.
type unindexedReferenceError struct {
	definition *node.PropertyDef
}

func (e unindexedReferenceError) Error() string {
	return fmt.Sprintf(
		"store property definition %q (%s) in org %s: a reference to %s nodes must set Indexed: %v",
		e.definition.Name,
		e.definition.ID,
		e.definition.OrgID,
		e.definition.ReferenceTargetTypeKey,
		domain.ErrInvalidArgument,
	)
}

// Unwrap lets callers match domain.ErrInvalidArgument.
//
// The caller can distinguish a validation failure from a storage error.
//
//   - An unindexed reference yields domain.ErrInvalidArgument.
func (e unindexedReferenceError) Unwrap() error { return domain.ErrInvalidArgument }

func (s *PropertyDefStore) set(ctx context.Context, def *node.PropertyDef) error {
	var err error
	if def.Type == node.PropertyTypeUUID && def.ReferenceTargetTypeKey != "" && !def.Indexed {
		return unindexedReferenceError{definition: def}
	}

	encoded, err := json.Marshal(def)
	if err != nil {
		return nodeOperationFailure(ctx, "marshal property definition "+def.ID.String(), err)
	}

	changes, err := beginMutationAudit(ctx, def.OrgID)
	if err != nil {
		return err
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"set property definition "+def.ID.String(),
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			key := propertyDefKey(def.OrgID, def.ID)
			previous, readErr := transaction.Get(fdb.Key(key)).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read property definition "+def.ID.String(), readErr)
			}

			if len(previous) == 0 && def.Search == nil {
				if _, projectionErr := node.EffectiveSearchProjection(def); projectionErr != nil {
					return undeclaredDefinitionError{definition: def}
				}
			}

			if err := updatePropertyDefinition(
				ctx,
				transaction,
				s.clock.Now(),
				s.searchWork,
				def.OrgID,
				def.ID,
				previous,
				def,
			); err != nil {
				return err
			}

			transaction.Set(fdb.Key(key), encoded)

			return recordMetadataChange(
				ctx,
				transaction,
				changes,
				propertyDefTarget(def.ID, def.Name),
				previous,
				encoded,
			)
		},
	)
	if err != nil {
		return err
	}

	changes.finish(ctx)

	return nil
}
