package foundationdb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// Replace decodes and re-encodes the stored node type before comparing it
// with before.
//
// If the values match, Replace stores the stored record with each top-level
// field that differs between before and after taken from after, and returns
// true. Replace copies every other stored field with its stored bytes in
// stored order. The same transaction updates the type-key index and
// metadata epoch and writes one change event with the stored and
// replacement records when they differ. If the stored node type does not
// match before, Replace does not write and returns false.
//
//   - A different stored type prevents replacement.
func (s *NodeTypeStore) Replace(
	ctx context.Context,
	before *node.Type,
	after *node.Type,
) (bool, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.node_type.replace")(&operationErr)
	replaced, operationErr := s.replace(ctx, before, after)

	return replaced, operationErr
}

// storedNodeTypeEquals decodes stored as a node type and re-encodes it as
// JSON to compare it with expected. A missing record does not match.
func storedNodeTypeEquals(ctx context.Context, stored, expected []byte) (bool, error) {
	if len(stored) == 0 {
		return false, nil
	}

	var decoded node.Type
	if err := json.Unmarshal(stored, &decoded); err != nil {
		return false, searchReadFailure(ctx, "decode stored node type", err)
	}

	normalized, err := json.Marshal(decoded)
	if err != nil {
		wrapped := fmt.Errorf("encode stored node type: %w", err)
		slog.ErrorContext(
			ctx,
			"store.node_type.replace_failed",
			slog.String("err", wrapped.Error()),
		)

		return false, wrapped
	}

	return bytes.Equal(normalized, expected), nil
}

func (s *NodeTypeStore) replace(
	ctx context.Context,
	before *node.Type,
	after *node.Type,
) (bool, error) {
	var replaced bool
	expected, err := json.Marshal(before)
	if err != nil {
		return false, nodeOperationFailure(
			ctx,
			"encode expected node type "+before.ID.String(),
			err,
		)
	}

	encoded, err := json.Marshal(after)
	if err != nil {
		return false, nodeOperationFailure(
			ctx,
			"encode replacement node type "+after.ID.String(),
			err,
		)
	}

	changes, err := beginMutationAudit(ctx, after.OrgID)
	if err != nil {
		return false, err
	}

	err = transactSearch(
		ctx,
		s.db,
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			key := nodeTypeDefKey(after.OrgID, after.ID)
			previous, readErr := transaction.Get(fdb.Key(key)).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read node type "+after.ID.String(), readErr)
			}

			current, matchErr := storedNodeTypeEquals(ctx, previous, expected)
			replaced = current
			if matchErr != nil || !current {
				return matchErr
			}

			patched, patchErr := patchedNodeType(ctx, previous, expected, encoded)
			if patchErr != nil {
				return patchErr
			}

			if err := updateNodeTypeIndex(
				ctx,
				transaction,
				s.clock.Now(),
				s.searchWork,
				after.OrgID,
				after.ID,
				previous,
				after,
			); err != nil {
				return err
			}

			transaction.Set(fdb.Key(key), patched)

			return recordMetadataChange(
				ctx,
				transaction,
				changes,
				nodeTypeTarget(after.ID, after.TypeKey),
				previous,
				patched,
			)
		},
	)
	if err != nil {
		return false, err
	}

	changes.finish(ctx)

	return replaced, nil
}
