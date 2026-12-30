package ops

import (
	"context"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

// Run looks up name, opens an env, runs the op, and closes the env.
//
// Returns an error if the op is unknown or fails.
//
//	"repair.read"
func Run(ctx context.Context, cfg *config.Config, name string) error {
	op, ok := Get(name)
	if !ok {
		return &opsError{message: "unknown op: " + name}
	}

	return runOperation(ctx, cfg, op, op.Run)
}

// RunDryRun looks up the operation by name and calls its DryRun function.
//
// It returns an error if the operation does not exist, does not define
// DryRun, or fails during DryRun.
//
//	"reindex"
func RunDryRun(ctx context.Context, cfg *config.Config, name string) error {
	operation, ok := Get(name)
	if !ok {
		return &opsError{message: "unknown op: " + name}
	}

	if operation.DryRun == nil {
		return dryRunUndeclaredError{Operation: name}
	}

	return runOperation(ctx, cfg, operation, operation.DryRun)
}

func runOperation(
	ctx context.Context,
	cfg *config.Config,
	operation Operation,
	work func(ctx context.Context, env *Env) error,
) error {
	ctx, span := telemetry.StartSpan(
		ctx,
		"ops.run",
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(attribute.String("ops.name", operation.Name)),
	)
	defer span.End()
	ctx = telemetry.WithTraceLogger(ctx, slog.String("op", operation.Name))
	env, err := NewEnv(ctx, cfg)
	if err != nil {
		return fmt.Errorf("ops.NewEnv: %w", err)
	}
	defer env.Close()
	env.Log = telemetry.L(ctx)

	env.Log.InfoContext(ctx, "ops.start", slog.String("op", operation.Name))
	if err := work(ctx, env); err != nil {
		env.Log.ErrorContext(
			ctx,
			"ops.failed",
			slog.String("op", operation.Name),
			slog.String("err", err.Error()),
		)

		return err
	}

	env.Log.InfoContext(ctx, "ops.completed", slog.String("op", operation.Name))

	return nil
}

type dryRunUndeclaredError struct {
	Operation string
}

func (failure dryRunUndeclaredError) Error() string {
	return fmt.Sprintf("op %s does not declare a dry run", failure.Operation)
}
