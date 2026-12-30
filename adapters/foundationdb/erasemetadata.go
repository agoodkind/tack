package foundationdb

import (
	"context"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
)

func deleteMetadata(
	ctx context.Context,
	database fdb.Database,
	orgID uuid.UUID,
	identifier uuid.UUID,
	kind string,
	key []byte,
	updateIndex func(fdb.Transaction, []byte) error,
	targetFor func(context.Context, uuid.UUID, []byte) (audit.Target, error),
) error {
	changes, err := beginMutationAudit(ctx, orgID)
	if err != nil {
		return err
	}

	record := kind + " " + identifier.String()
	err = runNodeMutation(
		ctx,
		database,
		"delete "+record,
		func(transaction fdb.Transaction) error {
			changes.startAttempt()
			previous, readErr := transaction.Get(fdb.Key(key)).Get()
			if readErr != nil {
				return searchReadFailure(ctx, "read "+record, readErr)
			}

			if err := updateIndex(transaction, previous); err != nil {
				return err
			}

			transaction.Clear(fdb.Key(key))
			target, err := targetFor(ctx, identifier, previous)
			if err != nil {
				return err
			}

			return recordMetadataChange(ctx, transaction, changes, target, previous, nil)
		},
	)
	if err != nil {
		return err
	}

	changes.finish(ctx)

	return nil
}
