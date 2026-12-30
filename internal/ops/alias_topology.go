package ops

import (
	"context"
	"fmt"
	"log/slog"

	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

func verifySearchTopology(
	ctx context.Context,
	adapter *search.Adapter,
	topology config.SearchTopology,
	index string,
	modelID string,
) error {
	logger := telemetry.L(ctx)
	settings, err := adapter.IndexSettings(ctx, index)
	if err != nil {
		wrapped := fmt.Errorf("read search index settings %s: %w", index, err)
		logger.ErrorContext(
			ctx,
			"search.verify.settings_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	if settings.Primaries != topology.Primaries ||
		settings.RoutingShards != topology.RoutingShards ||
		settings.Replicas != topology.Replicas {
		wrapped := &opsError{
			message: fmt.Sprintf(
				"search topology %d/%d/%d does not match %d/%d/%d",
				settings.Primaries,
				settings.RoutingShards,
				settings.Replicas,
				topology.Primaries,
				topology.RoutingShards,
				topology.Replicas,
			),
		}
		logger.ErrorContext(
			ctx,
			"search.verify.topology_mismatch",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	model := search.PinnedModel
	model.ID = modelID
	if err := adapter.VerifyIndex(
		ctx,
		index,
		search.IndexSpec{
			Model:          model,
			MappingVersion: search.MappingVersion,
			Primaries:      topology.Primaries,
			RoutingShards:  topology.RoutingShards,
			Replicas:       topology.Replicas,
		},
	); err != nil {
		wrapped := fmt.Errorf("verify search index %s: %w", index, err)
		logger.ErrorContext(
			ctx,
			"search.verify.index_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	return verifySearchAlias(ctx, adapter, index)
}

func verifySearchAlias(ctx context.Context, adapter *search.Adapter, index string) error {
	logger := telemetry.L(ctx)
	aliasTarget, err := adapter.AliasTarget(ctx, "node-pages")
	if err != nil {
		wrapped := fmt.Errorf("read search alias node-pages: %w", err)
		logger.ErrorContext(ctx, "search.verify.alias_failed", slog.String("err", wrapped.Error()))

		return wrapped
	}

	if aliasTarget != index {
		wrapped := &opsError{
			message: fmt.Sprintf(
				"search alias node-pages points to %q, want the serving index %q that FoundationDB records",
				aliasTarget,
				index,
			),
		}
		logger.ErrorContext(
			ctx,
			"search.verify.alias_mismatch",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	if err := adapter.WaitGreen(ctx, index, search.DefaultGreenWait); err != nil {
		wrapped := fmt.Errorf("verify green search index %s: %w", index, err)
		logger.ErrorContext(
			ctx,
			"search.verify.health_failed",
			slog.String("err", wrapped.Error()),
			slog.String("index", index),
		)

		return wrapped
	}

	return nil
}
