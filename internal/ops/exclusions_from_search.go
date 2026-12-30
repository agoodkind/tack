package ops

import (
	"context"
	"log/slog"

	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// searchVerifyExpiredBound limits the expired sessions counted by ops search
// verify. It bounds the range loaded by one read.
const searchVerifyExpiredBound = 10000

// searchVerifyOutput lists excluded nodes and property warnings for properties
// that indexed text omits. It also lists stuck work items with attempt counts
// at or past the attempt limit.
type searchVerifyOutput struct {
	clispec.ResultMarker

	ExcludedNodes    int                     `json:"excluded_nodes"`
	Exclusions       []searchExclusionOutput `json:"exclusions"`
	PropertyWarnings int                     `json:"property_warnings"`
	Warnings         []searchWarningOutput   `json:"warnings"`
	StuckWorkItems   int                     `json:"stuck_work_items"`
	StuckWork        []searchStuckWorkOutput `json:"stuck_work"`
	// ExpiredSessions counts sessions with expiry keys from an earlier minute.
	// The count is limited by searchVerifyExpiredBound.
	ExpiredSessions int `json:"expired_sessions"`
	// ExpiredSessionsTruncated is true when more sessions exist past the bound.
	ExpiredSessionsTruncated bool `json:"expired_sessions_truncated"`
}

// searchWarningOutput reports one property that a node's indexed text omits.
// PropertyDefID is empty for an undeclared property.
type searchWarningOutput struct {
	NodeID            string `json:"node_id"`
	OrgID             string `json:"org_id"`
	PropertyName      string `json:"property_name"`
	PropertyDefID     string `json:"property_def_id"`
	Revision          string `json:"revision"`
	ProjectionVersion string `json:"projection_version"`
	Reason            string `json:"reason"`
	Message           string `json:"message"`
}

// searchExclusionOutput is one excluded node. Class and Index are the work
// class and physical index of the failure that excluded the node.
type searchExclusionOutput struct {
	NodeID     string `json:"node_id"`
	OrgID      string `json:"org_id"`
	Class      string `json:"class"`
	Index      string `json:"index"`
	Reason     string `json:"reason"`
	ExcludedAt string `json:"excluded_at"`
}

// reportSearchWorkState writes every exclusion and every work item that
// FoundationDB records at or past the attempt limit. It also writes a
// bounded count of expired search sessions. An excluded node does not
// fail verification. The first error lists each work item at or past the
// limit. The second reports a failed read or write.
func reportSearchWorkState(
	ctx context.Context,
	factory *cli.Factory,
	sink clispec.ResultSink,
) (error, error) {
	env, err := NewEnv(ctx, factory.Cfg)
	if err != nil {
		return nil, searchVerifyFailure(ctx, "open search exclusion environment", err)
	}
	defer env.Close()
	output := searchVerifyOutput{
		ResultMarker:             clispec.ResultMarker{},
		ExcludedNodes:            0,
		Exclusions:               []searchExclusionOutput{},
		PropertyWarnings:         0,
		Warnings:                 []searchWarningOutput{},
		StuckWorkItems:           0,
		StuckWork:                []searchStuckWorkOutput{},
		ExpiredSessions:          0,
		ExpiredSessionsTruncated: false,
	}
	if err := listSearchExclusions(ctx, env, &output); err != nil {
		return nil, err
	}

	if err := listSearchWarnings(ctx, env, &output); err != nil {
		return nil, err
	}

	if err := listStuckSearchWork(ctx, env, &output); err != nil {
		return nil, err
	}

	if err := countExpiredSessions(ctx, env, &output); err != nil {
		return nil, err
	}

	telemetry.L(ctx).InfoContext(
		ctx,
		"search.verify.work_state_listed",
		slog.Int("excluded_nodes", output.ExcludedNodes),
		slog.Int("property_warnings", output.PropertyWarnings),
		slog.Int("stuck_work_items", output.StuckWorkItems),
		slog.Int("expired_sessions", output.ExpiredSessions),
		slog.Bool("expired_sessions_truncated", output.ExpiredSessionsTruncated),
	)
	if err := clispec.WriteJSONValue(ctx, sink, output); err != nil {
		return nil, searchVerifyFailure(ctx, "write search work state", err)
	}

	return stuckWorkError(ctx, output.StuckWork), nil
}
