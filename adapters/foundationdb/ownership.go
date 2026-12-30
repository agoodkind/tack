package foundationdb

import (
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
)

// claimReferenceKeys claims keys for a node without prior claims, such as
// a newly created node. It skips the reverse-index read when the type does
// not declare reference keys.
func claimReferenceKeys(
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	keys []node.ReferenceKey,
) error {
	if len(keys) == 0 {
		return nil
	}

	return writeReferenceKeys(transaction, orgID, nodeID, keys)
}

func writeReferenceKeys(
	transaction fdb.Transaction,
	orgID uuid.UUID,
	nodeID uuid.UUID,
	keys []node.ReferenceKey,
) error {
	if err := clearReferenceKeys(transaction, orgID, nodeID); err != nil {
		return err
	}

	for _, key := range keys {
		forwardKey := fdb.Key(nodeReferenceKey(orgID, key.TemplateName, key.Encoded))
		existing, err := transaction.Get(forwardKey).Get()
		if err != nil {
			slog.Error("node.reference.read_failed", slog.String("err", err.Error()))

			return fmt.Errorf(
				"read reference %q for template %q: %w",
				key.Encoded,
				key.TemplateName,
				err,
			)
		}

		if len(existing) == 0 {
			transaction.Set(forwardKey, []byte(nodeID.String()))
			transaction.Set(
				fdb.Key(nodeReferenceOwnedKey(orgID, nodeID, key.TemplateName)),
				[]byte(key.Encoded),
			)

			continue
		}

		ownerID, err := uuid.Parse(string(existing))
		if err != nil {
			slog.Error("node.reference.owner_invalid", slog.String("err", err.Error()))

			return fmt.Errorf(
				"parse holder for reference %q and template %q: %w",
				key.Encoded,
				key.TemplateName,
				err,
			)
		}

		if ownerID == nodeID {
			continue
		}

		err = fmt.Errorf(
			"reference %q for template %q is held by node %s: %w",
			key.Encoded,
			key.TemplateName,
			ownerID,
			domain.ErrConflict,
		)
		slog.Error("node.reference.conflict", slog.String("err", err.Error()))

		return err
	}

	return nil
}

func clearReferenceKeys(transaction fdb.Transaction, orgID, nodeID uuid.UUID) error {
	keyRange, err := fdb.PrefixRange(nodeReferenceOwnedPrefix(orgID, nodeID))
	if err != nil {
		slog.Error("node.reference.prefix_failed", slog.String("err", err.Error()))

		return fmt.Errorf("prefix references for node %s: %w", nodeID, err)
	}

	ownedKeys, err := transaction.GetRange(keyRange, fdb.RangeOptions{}).GetSliceWithError()
	if err != nil {
		slog.Error("node.reference.scan_failed", slog.String("err", err.Error()))

		return fmt.Errorf("scan references for node %s: %w", nodeID, err)
	}

	for _, ownedKey := range ownedKeys {
		fields, unpackErr := tuple.Unpack(stripPrefix(ownedKey.Key))
		if unpackErr != nil || len(fields) != 4 {
			// A malformed reverse entry cannot name its forward key. Clearing
			// the range anyway would orphan that forward claim, blocking the
			// reference forever, so fail the transaction instead.
			err := fmt.Errorf(
				"%w %s is malformed: %s",
				errReverseReferenceEntryForNode,
				nodeID,
				ownedKey.Key,
			)
			slog.Error("node.reference.reverse_entry_malformed", slog.String("err", err.Error()))

			return err
		}

		templateName, ok := fields[3].(string)
		if !ok {
			err := fmt.Errorf(
				"%w %s has a non-string template name: %s",
				errReverseReferenceEntryForNode,
				nodeID,
				ownedKey.Key,
			)
			slog.Error("node.reference.reverse_entry_malformed", slog.String("err", err.Error()))

			return err
		}

		transaction.Clear(fdb.Key(nodeReferenceKey(orgID, templateName, string(ownedKey.Value))))
	}

	transaction.ClearRange(keyRange)

	return nil
}
