package ops

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

const (
	invalidInputCode      = "input_invalid"
	rolloutInProgressCode = "rollout_in_progress"
)

var errUnknownCandidate = errors.New("the candidate is not a registered access policy version")

type searchRolloutInput struct {
	Authority string `json:"authority"`
	Candidate string `json:"candidate"`
}

func (searchRolloutInput) isCommandInput() {}

type opsClockSource struct{}

func (opsClockSource) Now() time.Time { return opsNow() }

func (opsClockSource) Since(start time.Time) time.Duration { return opsNow().Sub(start) }

func searchRolloutCommand(factory *cli.Factory) *cobra.Command {
	input := searchRolloutInput{Authority: "", Candidate: ""}
	cmd := &cobra.Command{
		Use:   "access-rollout",
		Short: "Begin an access policy rollout for one permission authority.",
		Args:  cobra.NoArgs,
	}
	cmd.Flags().StringVar(
		&input.Authority,
		"authority",
		"",
		"Specify the permission authority (organization) UUID.",
	)
	cmd.Flags().StringVar(
		&input.Candidate,
		"candidate",
		"",
		"Specify the registered policy version to roll out.",
	)
	_ = cmd.MarkFlagRequired("authority")
	_ = cmd.MarkFlagRequired("candidate")
	encodeInput := func() (json.RawMessage, error) { return encodeCommandInput(input) }
	spec := searchRolloutSpec()
	clispec.AttachExternalPreview(
		cmd,
		factory,
		spec,
		encodeInput,
		func(ctx context.Context, steps audit.StepRecorder) (audit.OutcomeDetails, error) {
			return runSearchRolloutRecorded(ctx, factory, input, clispec.NewCLISink(factory), steps)
		},
		recordedSearchPreview(
			factory,
			spec,
			encodeInput,
			func(ctx context.Context, sink clispec.ResultSink) error {
				return previewSearchRollout(ctx, factory, input, sink)
			},
		),
	)

	return cmd
}

func searchRolloutSpec() audit.Spec {
	return audit.Spec{
		Verb:    string(audit.VerbOpsSearchAccessRollout),
		Mutates: true,
		Class:   audit.OperationExternal,
		Targets: func(ctx context.Context, input json.RawMessage) (
			[]audit.Target,
			error,
		) {
			var decoded searchRolloutInput
			if err := json.Unmarshal(input, &decoded); err != nil {
				return nil, searchRolloutFailure(ctx, "decode access rollout input", err)
			}

			return []audit.Target{
				externalTarget(searchdomain.AccessRolloutTargetReference(decoded.Authority)),
			}, nil
		},
		SafeInput: func(input json.RawMessage) (json.RawMessage, error) { return input, nil },

		Atomic:                     false,
		Reads:                      false,
		CreatesAuditInfrastructure: false,
	}
}
