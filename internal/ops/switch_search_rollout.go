package ops

import (
	"context"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

type accessRolloutEvidence struct {
	AuthorityID        string `json:"authority_id"`
	CandidateVersion   string `json:"candidate_version"`
	ExpectedGeneration int64  `json:"expected_generation"`
	ActiveVersion      string `json:"active_version"`
}

func (accessRolloutEvidence) isStepEvidence() {}

func runSearchRolloutRecorded(
	ctx context.Context,
	factory *cli.Factory,
	input searchRolloutInput,
	sink clispec.ResultSink,
	steps audit.StepRecorder,
) (audit.OutcomeDetails, error) {
	authorityID, err := uuid.Parse(input.Authority)
	if err != nil {
		wrapped := searchRolloutFailure(ctx, "parse authority "+input.Authority, err)

		return commandOutcome(audit.OutcomeRefused, invalidInputCode, wrapped), wrapped
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		wrapped := searchRolloutFailure(ctx, "open search rollout environment", err)

		return commandOutcome(audit.OutcomeFailed, commandFailedCode, wrapped), wrapped
	}
	defer env.Close()
	policies := env.Stores.SearchPolicySet()
	if !policies.Supports(input.Candidate) {
		wrapped := searchRolloutFailure(
			ctx,
			"check candidate version "+input.Candidate,
			errUnknownCandidate,
		)

		return commandOutcome(audit.OutcomeRefused, invalidInputCode, wrapped), wrapped
	}

	rollouts := env.Stores.SearchRollouts(opsClockSource{}, policies)
	current, err := rollouts.Current(ctx, authorityID)
	if err != nil {
		wrapped := searchRolloutFailure(
			ctx,
			"read access rollout of authority "+authorityID.String(),
			err,
		)

		return commandOutcome(audit.OutcomeFailed, commandFailedCode, wrapped), wrapped
	}

	if current.Phase != searchdomain.AccessStable {
		refused := commandOutcome(
			audit.OutcomeRefused,
			rolloutInProgressCode,
			searchdomain.ErrRolloutInProgress,
		)

		return refused, writeSearchRolloutResult(ctx, sink, rollouts, current, false)
	}

	initiation, err := commandInitiation(ctx)
	if err != nil {
		return commandOutcome(audit.OutcomeFailed, commandFailedCode, err), err
	}

	planned := accessRolloutEvidence{
		AuthorityID:        authorityID.String(),
		CandidateVersion:   input.Candidate,
		ExpectedGeneration: current.Generation,
		ActiveVersion:      current.ActiveVersion,
	}
	var begun searchdomain.AccessRollout
	details, err := searchStep(
		ctx,
		steps,
		searchdomain.AccessRolloutTargetReference(authorityID.String()),
		planned,
		func(ctx context.Context) error {
			rollout, beginErr := rollouts.Begin(
				ctx,
				searchdomain.BeginAccessRollout{
					AuthorityID:        authorityID,
					CandidateVersion:   input.Candidate,
					ExpectedGeneration: current.Generation,
					Initiation:         initiation,
				},
			)
			if beginErr != nil {
				return searchRolloutFailure(
					ctx,
					"begin access rollout of authority "+authorityID.String(),
					beginErr,
				)
			}

			begun = rollout

			return nil
		},
	)
	if err != nil {
		return details, err
	}

	return details, writeSearchRolloutResult(ctx, sink, rollouts, begun, false)
}

func previewSearchRollout(
	ctx context.Context,
	factory *cli.Factory,
	in searchRolloutInput,
	sink clispec.ResultSink,
) error {
	authorityID, err := uuid.Parse(in.Authority)
	if err != nil {
		return searchRolloutFailure(ctx, "parse authority "+in.Authority, err)
	}

	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return searchRolloutFailure(ctx, "open search rollout environment", err)
	}
	defer env.Close()
	rollouts := env.Stores.SearchRollouts(opsClockSource{}, env.Stores.SearchPolicySet())
	current, err := rollouts.Current(ctx, authorityID)
	if err != nil {
		return searchRolloutFailure(
			ctx,
			"read access rollout of authority "+authorityID.String(),
			err,
		)
	}

	return writeSearchRolloutResult(ctx, sink, rollouts, current, true)
}
