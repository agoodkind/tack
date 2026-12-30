package testenv

import (
	"context"
	"errors"
	"log/slog"
)

func fixtureFailure(ctx context.Context, operation string, failure error) error {
	slog.ErrorContext(
		ctx,
		"testenv.operation_failed",
		slog.String("operation", operation),
		slog.Any("err", errors.Unwrap(failure)),
	)

	return failure
}

func fixtureInputFailure(operation string, failure error) error {
	slog.Error(
		"testenv.input_failed",
		slog.String("operation", operation),
		slog.Any("err", errors.Unwrap(failure)),
	)

	return failure
}
