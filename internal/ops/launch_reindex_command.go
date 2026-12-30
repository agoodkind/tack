package ops

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"goodkind.io/tack/core/audit"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type searchReindexInput struct {
	Mode      string `json:"mode"`
	Primaries int    `json:"primaries"`
	Restored  bool   `json:"restored"`
}

func (searchReindexInput) isCommandInput() {}

type searchReindexOutput struct {
	clispec.ResultMarker

	RebuildID   string `json:"rebuild_id"`
	Mode        string `json:"mode"`
	State       string `json:"state"`
	SourceIndex string `json:"source_index"`
	TargetIndex string `json:"target_index"`
	Primaries   int    `json:"primary_shards"`
	Resumed     bool   `json:"resumed"`
	DryRun      bool   `json:"dry_run"`
}

// searchReindexCommand builds `ops search reindex`. With --execute, the
// command records any replacement it begins as an external step on the
// serving index. Without --execute, its preview records the read of the
// replacement state and prints the replacement in progress or the planned
// replacement.
func searchReindexCommand(factory *cli.Factory) *cobra.Command {
	input := searchReindexInput{Mode: "full", Primaries: 0, Restored: false}
	cmd := &cobra.Command{
		Use:   "reindex",
		Short: "Replace the serving search index by a full FoundationDB rebuild or a native split",
		Args:  cobra.NoArgs,
	}
	cmd.Flags().StringVar(
		&input.Mode,
		"mode",
		"full",
		"This parameter selects full for a FoundationDB rebuild or split for a native split.",
	)
	cmd.Flags().IntVar(
		&input.Primaries,
		"primaries",
		0,
		"This parameter sets the primary shard count of the split target.",
	)
	cmd.Flags().BoolVar(
		&input.Restored,
		"restored",
		false,
		"This flag marks a rebuild after a FoundationDB restore. The rebuild rejects every existing search cursor.",
	)
	spec := externalSpec(audit.VerbOpsSearchReindex, "opensearch/serving-index")
	encodeInput := func() (json.RawMessage, error) { return encodeCommandInput(input) }
	clispec.AttachExternalPreview(
		cmd,
		factory,
		spec,
		encodeInput,
		func(ctx context.Context, steps audit.StepRecorder) (audit.OutcomeDetails, error) {
			return runSearchReindexRecorded(ctx, factory, input, clispec.NewCLISink(factory), steps)
		},
		recordedSearchPreview(
			factory,
			spec,
			encodeInput,
			func(ctx context.Context, sink clispec.ResultSink) error {
				return runSearchReindex(ctx, factory, input, sink)
			},
		),
	)

	return cmd
}

// runSearchReindex prints the replacement in progress or the planned
// replacement. If a replacement is not in progress, it requires valid search
// declarations and a default projection for each property definition without
// a declaration, and it validates the request against the serving index. It
// does not write to the search engine.
func runSearchReindex(
	ctx context.Context,
	factory *cli.Factory,
	input searchReindexInput,
	sink clispec.ResultSink,
) error {
	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return searchReindexFailure(ctx, "open search reindex environment", err)
	}
	defer env.Close()
	plan, err := planSearchReindex(ctx, factory, env, input)
	if err != nil {
		return err
	}

	if plan.running {
		return writeReindexResult(ctx, sink, plan.current, true, true)
	}

	planned := searchdomain.Rebuild{
		ID:            uuid.Nil,
		Mode:          plan.request.Mode,
		State:         "",
		SourceIndex:   plan.serving,
		TargetIndex:   "",
		ScanCursor:    "",
		VerifyCursor:  "",
		Failure:       "",
		PrimaryShards: plan.request.PrimaryShards,
		RoutingShards: plan.request.RoutingShards,
		Replicas:      plan.request.Replicas,
		ScanComplete:  false,
		Paused:        false,
		Restored:      plan.request.Restored,
		PausedAt:      time.Time{},
		Generation:    0,

		Initiation: searchdomain.Initiation{
			OperationID: uuid.Nil,
			ActorID:     uuid.Nil,
			Operation:   nil,
		},
	}

	return writeReindexResult(ctx, sink, planned, false, true)
}
