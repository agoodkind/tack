package datagen

import (
	"context"
	"fmt"
	"time"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/runtime"
)

const (
	cohortWaitDeadline = 15 * time.Minute
	cohortPollInterval = 10 * time.Second
	matchRankedTargets = "ranked_targets"
	matchExact         = "exact"
)

// SearchCohortVerification is the outcome of one cohort verification.
// Verified is true when Cases is nonempty and every case passes.
type SearchCohortVerification struct {
	Verified      bool               `json:"verified"`
	WaitCompleted bool               `json:"wait_completed"`
	WaitDuration  string             `json:"wait_duration"`
	Cases         []SearchCohortCase `json:"cases"`
}

// SearchCohortCase is the outcome of one manifest case.
// Ranks records each expected node's search position starting at 1.
// A value of 0 means the traversal did not return the node.
type SearchCohortCase struct {
	Query      string `json:"query"`
	NodeType   string `json:"node_type"`
	Match      string `json:"match"`
	RankLimit  int    `json:"rank_limit"`
	Passed     bool   `json:"passed"`
	Ranks      []int  `json:"ranks"`
	Returned   int    `json:"returned"`
	Unexpected int    `json:"unexpected"`
	Error      string `json:"error,omitempty"`
}

// cohortSession searches as one workspace actor through authenticated MCP.
type cohortSession struct {
	driver *Driver
	titles *SearchTitles
	token  string
	entry  string
	limits searchLimits
}

// VerifySearchCohort prepares the cohort that PrepareSearchManifest writes
// for seed from the embedded corpus and checks every manifest case.
//
// VerifySearchCohort requires separate search workers to index the cohort.
//
//	SearchCohortVerification{Verified: true, WaitCompleted: true}
func VerifySearchCohort(ctx context.Context, cfg *config.Config, seed int64) (
	SearchManifest,
	SearchCohortVerification,
	error,
) {
	var verification SearchCohortVerification
	if err := ValidateTarget(cfg); err != nil {
		return SearchManifest{}, verification, loggedError(
			ctx,
			"qa datagen: validate cohort target",
			err,
		)
	}
	if !cfg.SearchPublicEnabled {
		return SearchManifest{}, verification, loggedError(
			ctx,
			"qa datagen: verify cohort",
			errPublicSearchDisabled,
		)
	}
	limits, err := config.LoadSearchQuerySettings(ctx)
	if err != nil {
		return SearchManifest{}, verification, loggedError(
			ctx,
			"qa datagen: load search settings for cohort",
			err,
		)
	}
	scale, err := ParseScale(searchVerificationScale)
	if err != nil {
		return SearchManifest{}, verification, err
	}
	graph, err := runtime.BuildGraph(ctx, cfg)
	if err != nil {
		return SearchManifest{}, verification, loggedError(
			ctx,
			"qa datagen: build runtime for cohort verification",
			err,
		)
	}
	defer graph.Close()
	identities, err := BootstrapIdentities(ctx, cfg, seed, scale)
	if err != nil {
		return SearchManifest{}, verification, err
	}
	manifest, err := PrepareSearchManifest(ctx, cfg, seed, nil)
	if err != nil {
		return manifest, verification, err
	}
	workspace := identities.Workspaces[0]
	if workspace.Slug != manifest.WorkspaceReference {
		return manifest, verification, fmt.Errorf(
			"qa datagen: cohort workspace %s differs from actor workspace %s",
			manifest.WorkspaceReference,
			workspace.Slug,
		)
	}
	titles := NewSearchTitles()
	for _, prepared := range manifest.Nodes {
		titles.Add(SearchItem{Title: prepared.Name, NodeType: prepared.NodeType}, prepared.ID)
	}
	session := cohortSession{
		driver: NewDriver(graph, false, seed),
		titles: titles,
		token:  workspace.Actors[0].Token,
		entry:  workspace.Slug,
		limits: searchLimits{
			MaxResults:       limits.MaxResults,
			MaxResponseBytes: limits.MaxResponseBytes,
			IdleTimeout:      limits.IdleTimeout,
		},
	}
	verification, err = session.verify(ctx, manifest.Cases)
	return manifest, verification, err
}
