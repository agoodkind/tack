package datagen

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/core/clock"
)

func (s cohortSession) verify(ctx context.Context, cases []SearchManifestCase) (
	SearchCohortVerification,
	error,
) {
	waited, completed, err := s.waitForTargets(ctx, cases)
	if err != nil {
		return SearchCohortVerification{}, err
	}
	results := make([]SearchCohortCase, 0, len(cases))
	verified := len(cases) > 0
	for _, testCase := range cases {
		result := s.checkCase(ctx, testCase)
		slog.DebugContext(
			ctx,
			"qa.datagen.cohort_case_checked",
			slog.String("query", result.Query),
			slog.String("node_type", result.NodeType),
			slog.String("match", result.Match),
			slog.Bool("passed", result.Passed),
			slog.String("ranks", fmt.Sprint(result.Ranks)),
			slog.String("error", result.Error),
		)
		verified = verified && result.Passed
		results = append(results, result)
	}
	slog.InfoContext(
		ctx,
		"qa.datagen.cohort_checked",
		slog.Bool("verified", verified),
		slog.Bool("wait_completed", completed),
		slog.Duration("wait_duration", waited),
		slog.Int("cases", len(results)),
	)
	return SearchCohortVerification{
		Verified:      verified,
		WaitCompleted: completed,
		WaitDuration:  waited.String(),
		Cases:         results,
	}, nil
}

// waitForTargets searches every case until each traversal returns every
// expected node or cohortWaitDeadline passes.
// missingTargets counts every expected node in a case as missing
// when the case search fails.
func (s cohortSession) waitForTargets(ctx context.Context, cases []SearchManifestCase) (
	time.Duration,
	bool,
	error,
) {
	started := clock.Now()
	deadline := started.Add(cohortWaitDeadline)
	for {
		missing := s.missingTargets(ctx, cases)
		elapsed := clock.Now().Sub(started)
		if missing == 0 {
			return elapsed, true, nil
		}
		slog.DebugContext(
			ctx,
			"qa.datagen.cohort_waiting",
			slog.Int("missing_targets", missing),
			slog.Duration("elapsed", elapsed),
		)
		if clock.Now().After(deadline) {
			return elapsed, false, nil
		}
		timer := time.NewTimer(cohortPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return elapsed, false, loggedError(
				ctx,
				"qa datagen: wait for cohort targets",
				ctx.Err(),
			)
		case <-timer.C:
		}
	}
}
