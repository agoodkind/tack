package foundationdb

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

const maxStrictScanNodes = 100

// StrictActivation reads the strict validation activation record.
//
// The record applies across organizations.
//
//   - The record can include the activation time.
func (s *NodeStore) StrictActivation(
	ctx context.Context,
) (node.StrictActivation, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.strict.activation")(&operationErr)
	activation, operationErr := s.strictActivation(ctx)

	return activation, operationErr
}

// ActivateStrict compares the current bucket epochs and metadata epochs
// with evidence in one transaction.
//
// It writes the activation record only when all epochs match. If any epoch
// differs, it does not write the record and returns the changes with
// [node.ErrStrictEvidenceChanged]. If strict validation is already active,
// it returns [domain.ErrConflict].
//
//   - A changed bucket epoch can prevent activation.
func (s *NodeStore) ActivateStrict(
	ctx context.Context,
	evidence node.StrictEvidence,
	activation node.StrictActivation,
) (node.StrictEvidenceChange, error) {
	var operationErr error
	defer telemetry.FDBOp(ctx, "store.strict.activate")(&operationErr)
	change, operationErr := s.activateStrict(ctx, evidence, activation)

	return change, operationErr
}

func (s *NodeStore) strictActivation(
	ctx context.Context,
) (node.StrictActivation, error) {
	var activation node.StrictActivation
	err := runNodeReadTransaction(
		ctx,
		s.db,
		"read strict validation activation",
		func(tr fdb.Transaction) error {
			var readErr error
			activation, readErr = readStrictActivation(ctx, tr)

			return readErr
		},
	)

	return activation, err
}

func (s *NodeStore) activateStrict(
	ctx context.Context,
	evidence node.StrictEvidence,
	activation node.StrictActivation,
) (node.StrictEvidenceChange, error) {
	var change node.StrictEvidenceChange
	encoded, err := json.Marshal(activation)
	if err != nil {
		slog.ErrorContext(ctx, "strict.activation_failed", slog.String("err", err.Error()))

		return change, fmt.Errorf("encode the strict validation activation record: %w", err)
	}

	err = runNodeMutation(
		ctx,
		s.db,
		"activate strict validation",
		func(transaction fdb.Transaction) error {
			current, readErr := readStrictActivation(ctx, transaction)
			if readErr != nil {
				return readErr
			}

			if current.Active {
				return fmt.Errorf(
					"strict validation is already active since scan %s: %w",
					current.ScanID,
					domain.ErrConflict,
				)
			}

			later, readErr := readStrictEvidence(ctx, transaction)
			if readErr != nil {
				return readErr
			}

			change = evidence.Compare(later)
			if !change.Empty() {
				return fmt.Errorf("activate strict validation: %w", node.ErrStrictEvidenceChanged)
			}

			transaction.Set(fdb.Key(strictActivationKey()), encoded)

			return nil
		},
	)
	if err != nil {
		return change, err
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"strict.activated",
		slog.String("scan_id", activation.ScanID.String()),
		slog.Int("records_validated", activation.RecordsValidated),
	)

	return change, nil
}
