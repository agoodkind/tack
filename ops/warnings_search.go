package ops

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/telemetry"
)

// listSearchExclusions adds every recorded exclusion to output.
func listSearchExclusions(ctx context.Context, env *Env, output *searchVerifyOutput) error {
	cursor := ""

	for {
		page, err := env.Stores.SearchExclusions(ctx, cursor)
		if err != nil {
			return searchVerifyFailure(ctx, "list search exclusions", err)
		}

		for _, exclusion := range page.Exclusions {
			output.Exclusions = append(
				output.Exclusions,
				searchExclusionOutput{
					NodeID:     exclusion.NodeID.String(),
					OrgID:      exclusion.OrgID.String(),
					Class:      string(exclusion.Class),
					Index:      exclusion.Index,
					Reason:     exclusion.Reason,
					ExcludedAt: exclusion.ExcludedAt.UTC().Format(time.RFC3339),
				},
			)
		}

		if page.Done {
			break
		}

		cursor = page.NextCursor
	}

	output.ExcludedNodes = len(output.Exclusions)

	return nil
}

// listSearchWarnings adds every verified property warning to output.
// Warnings do not fail verification.
func listSearchWarnings(ctx context.Context, env *Env, output *searchVerifyOutput) error {
	cursor := ""

	for {
		page, err := env.Stores.SearchWarnings(ctx, cursor)
		if err != nil {
			return searchVerifyFailure(ctx, "list search property warnings", err)
		}

		for _, warning := range page.Warnings {
			definitionID := ""
			if warning.PropertyDefID != uuid.Nil {
				definitionID = warning.PropertyDefID.String()
			}

			output.Warnings = append(
				output.Warnings,
				searchWarningOutput{
					NodeID:            warning.NodeID.String(),
					OrgID:             warning.OrgID.String(),
					PropertyName:      warning.PropertyName,
					PropertyDefID:     definitionID,
					Revision:          warning.Revision,
					ProjectionVersion: warning.ProjectionVersion,
					Reason:            string(warning.Reason),
					Message:           warning.Message,
				},
			)
		}

		if page.Done {
			break
		}

		cursor = page.NextCursor
	}

	output.PropertyWarnings = len(output.Warnings)

	return nil
}

// countExpiredSessions sets the expired session count and truncation fields.
// It reads one session past the bound to detect truncation.
func countExpiredSessions(ctx context.Context, env *Env, output *searchVerifyOutput) error {
	expired, err := env.Stores.SearchSessions(
		clock.Wall{},
		0,
	).ExpiredSessions(
		ctx,
		searchVerifyExpiredBound+1,
	)
	if err != nil {
		return searchVerifyFailure(ctx, "count expired search sessions", err)
	}

	output.ExpiredSessions = min(len(expired), searchVerifyExpiredBound)
	output.ExpiredSessionsTruncated = len(expired) > searchVerifyExpiredBound

	return nil
}

func searchVerifyFailure(ctx context.Context, operation string, err error) error {
	wrapped := fmt.Errorf("%s: %w", operation, err)
	telemetry.L(ctx).ErrorContext(
		ctx,
		"search.verify.exclusions_failed",
		slog.String("err", wrapped.Error()),
	)

	return wrapped
}
