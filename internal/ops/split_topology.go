package ops

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/core/config"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// reindexTopology sets the topology of the requested mode. A full
// replacement uses the configured topology. A split keeps the serving
// routing and replica counts and requires a permitted primary count. An
// unknown mode gets an empty topology.
func reindexTopology(
	ctx context.Context,
	factory *cli.Factory,
	input searchReindexInput,
	serving string,
) (searchdomain.BeginRebuild, error) {
	request := searchdomain.BeginRebuild{
		Mode:          searchdomain.ReplacementMode(input.Mode),
		PrimaryShards: 0,
		RoutingShards: 0,
		Replicas:      0,
		Restored:      input.Restored,
		Reason:        "operator request",

		Initiation: searchdomain.Initiation{
			OperationID: uuid.Nil,
			ActorID:     uuid.Nil,
			Operation:   nil,
		},
	}
	switch request.Mode {
	case searchdomain.ReplacementFull:
		topology, err := config.LoadSearchTopology(ctx)
		if err != nil {
			return request, searchReindexFailure(ctx, "load search topology", err)
		}

		request.PrimaryShards = topology.Primaries
		request.RoutingShards = topology.RoutingShards
		request.Replicas = topology.Replicas
	case searchdomain.ReplacementSplit:
		settings, err := validateSplit(ctx, factory, serving, input.Primaries)
		if err != nil {
			return request, err
		}

		request.PrimaryShards = input.Primaries
		request.RoutingShards = settings.RoutingShards
		request.Replicas = settings.Replicas
	}

	return request, nil
}

func validateSplit(
	ctx context.Context,
	f *cli.Factory,
	serving string,
	primaries int,
) (search.PhysicalSettings, error) {
	adapter, err := newSearchMaintenanceAdapter(ctx, f.Cfg)
	if err != nil {
		var empty search.PhysicalSettings

		return empty, searchReindexFailure(ctx, "create search adapter", err)
	}

	closeAdapter := searchAdapterCloser(ctx, adapter)
	defer func() { _ = closeAdapter() }()

	settings, err := adapter.ValidateSplit(ctx, serving, primaries)
	if err != nil {
		return settings, searchReindexFailure(ctx, "validate split of "+serving, err)
	}

	if err := closeAdapter(); err != nil {
		return settings, searchReindexFailure(ctx, "close search adapter", err)
	}

	return settings, nil
}

func writeReindexResult(
	ctx context.Context,
	sink clispec.ResultSink,
	rebuild searchdomain.Rebuild,
	resumed bool,
	dryRun bool,
) error {
	output := searchReindexOutput{
		ResultMarker: clispec.ResultMarker{},
		RebuildID:    rebuild.ID.String(),
		Mode:         string(rebuild.Mode),
		State:        string(rebuild.State),
		SourceIndex:  rebuild.SourceIndex,
		TargetIndex:  rebuild.TargetIndex,
		Primaries:    rebuild.PrimaryShards,
		Resumed:      resumed,
		DryRun:       dryRun,
	}
	if err := clispec.WriteJSONValue(ctx, sink, output); err != nil {
		return searchReindexFailure(ctx, "write index replacement result", err)
	}

	return nil
}

func searchReindexFailure(ctx context.Context, operation string, err error) error {
	wrapped := fmt.Errorf("search reindex: %s: %w", operation, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.reindex.command_failed",
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}
