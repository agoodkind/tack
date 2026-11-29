package runtime

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/adapters/mcp/tools"
	searchadapter "goodkind.io/tack/internal/adapters/search"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/service"
	"goodkind.io/tack/internal/telemetry"
)

func bindSearchRuntime(
	ctx context.Context,
	cfg *config.Config,
	stores *fdbadapter.Stores,
	source clock.Clock,
) (searchRuntime, tools.SearchBinding, error) {
	search, err := buildSearchRuntime(ctx, cfg, stores, source)
	if err != nil {
		return search, tools.SearchBinding{}, err
	}

	binding, err := buildSearchQuery(ctx, cfg, stores, search, source)
	if err != nil && search.adapter != nil {
		err = errors.Join(err, search.adapter.Close(ctx))
	}

	return search, binding, err
}

// buildSearchQuery constructs the ranker, session store, summary reader,
// and search service behind tack_search. While OPENSEARCH_PUBLIC_ENABLED is
// false it returns a binding without a runner, and tack_search keeps the
// fixed unavailable response. Index workers run in either state.
func buildSearchQuery(
	ctx context.Context,
	cfg *config.Config,
	stores *fdbadapter.Stores,
	search searchRuntime,
	source clock.Clock,
) (tools.SearchBinding, error) {
	disabled := tools.SearchBinding{Runner: nil, Cursors: nil}
	if !cfg.SearchPublicEnabled {
		telemetry.L(ctx).InfoContext(ctx, "search.public.disabled")
		return disabled, nil
	}

	if search.adapter == nil {
		return disabled, searchRuntimeFailure(
			ctx,
			"enable public search",
			errors.New("OPENSEARCH_PUBLIC_ENABLED requires OPENSEARCH_ENDPOINT"),
		)
	}

	settings, err := config.LoadSearchQuerySettings(ctx)
	if err != nil {
		return disabled, searchRuntimeFailure(ctx, "load search query settings", err)
	}

	cursorKey, err := settings.CursorKeyBytes()
	if err != nil {
		return disabled, searchRuntimeFailure(ctx, "decode search cursor key", err)
	}

	policies := stores.SearchPolicySet()
	sessions := stores.SearchSessions(source, settings.IdleTimeout)
	ranker := search.adapter.Ranker(searchadapter.RankerSettings{
		KeepAlive:  settings.IdleTimeout,
		TokenBytes: settings.MaxTokenBytes,
		BatchSize:  settings.BatchSize,
	})
	runner := service.NewSearchQueryService(
		service.SearchQueryPorts{
			Ranker:      ranker,
			Sessions:    sessions,
			Expired:     sessions,
			Summaries:   stores.NodeSummaries(policies),
			Access:      fdbadapter.NewSearchQueryAccess(policies),
			Versions:    stores.SearchRollouts(source, policies),
			Index:       stores,
			Generations: stores,
		},
		source,
		settings,
	)
	telemetry.L(ctx).InfoContext(
		ctx,
		"search.public.enabled",
		slog.Int("max_results", settings.MaxResults),
		slog.Int("max_batches", settings.MaxBatches),
		slog.Duration("idle_timeout", settings.IdleTimeout),
	)

	return tools.SearchBinding{Runner: runner, Cursors: tools.NewSearchCursorCodec(cursorKey)}, nil
}

// SearchPageText returns the stored page_text of every active page of nodeID
// in the serving index that FoundationDB records. Public search reads the
// same index.
func (g *Graph) SearchPageText(ctx context.Context, nodeID uuid.UUID) ([]string, error) {
	if g.search.adapter == nil {
		return nil, searchRuntimeFailure(
			ctx,
			"read search page text",
			errors.New("OPENSEARCH_ENDPOINT is not set"),
		)
	}

	index, err := g.fdbStores.ServingSearchIndex(ctx)
	if err != nil {
		return nil, searchRuntimeFailure(ctx, "read serving search index", err)
	}

	texts, err := g.search.adapter.NodePageText(ctx, index, nodeID)
	if err != nil {
		return nil, searchRuntimeFailure(ctx, "read search page text of node "+nodeID.String(), err)
	}

	return texts, nil
}
