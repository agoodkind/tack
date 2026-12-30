package ops

import (
	"context"

	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/internal/cli"
)

// reindexPlan is the replacement in progress, or the serving index and the
// validated request of a new replacement.
type reindexPlan struct {
	current searchdomain.Rebuild
	running bool
	serving string
	request searchdomain.BeginRebuild
}

// planSearchReindex reads the replacement in progress. Without one, it
// requires valid search declarations and a default projection for each
// property definition without a declaration, reads the serving index, and
// validates the request before any engine write.
func planSearchReindex(
	ctx context.Context,
	factory *cli.Factory,
	env *Env,
	input searchReindexInput,
) (reindexPlan, error) {
	var plan reindexPlan
	current, running, err := env.Stores.SearchRebuilds(opsClockSource{}).CurrentRebuild(ctx)
	if err != nil {
		return plan, searchReindexFailure(ctx, "read index replacement", err)
	}

	plan.current, plan.running = current, running
	if running {
		return plan, nil
	}

	if err := requireSearchProjections(ctx, factory); err != nil {
		return plan, err
	}

	serving, err := env.Stores.ServingSearchIndex(ctx)
	if err != nil {
		return plan, searchReindexFailure(ctx, "read serving search index", err)
	}

	request, err := reindexRequest(ctx, factory, input, serving)
	if err != nil {
		return plan, err
	}

	plan.serving, plan.request = serving, request

	return plan, nil
}

// reindexRequest builds the replacement request and validates it with
// [searchdomain.BeginRebuild.Validate].
func reindexRequest(
	ctx context.Context,
	f *cli.Factory,
	in searchReindexInput,
	serving string,
) (searchdomain.BeginRebuild, error) {
	request, err := reindexTopology(ctx, f, in, serving)
	if err != nil {
		return searchdomain.BeginRebuild{}, err
	}

	if err := request.Validate(); err != nil {
		return searchdomain.BeginRebuild{}, searchReindexFailure(
			ctx,
			"validate index replacement",
			err,
		)
	}

	return request, nil
}
