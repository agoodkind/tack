package schemastatus

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/audit"
)

func formatOutput(
	ctx context.Context,
	status Status,
	err error,
	jsonOutput bool,
) (audit.OperatorReadOutput, error) {
	if err != nil {
		return audit.OperatorReadOutput{}, err
	}

	if !jsonOutput {
		return audit.OperatorReadOutput{
			Payload: []byte(status.Summary()),
		}, nil
	}

	body, err := json.Marshal(status)
	if err != nil {
		slog.ErrorContext(ctx, "migrate.status_encode_failed", slog.String("err", err.Error()))

		return audit.OperatorReadOutput{}, fmt.Errorf(
			"encode the migration state at version %d: %w",
			status.AppliedVersion,
			err,
		)
	}

	return audit.OperatorReadOutput{Payload: body}, nil
}
