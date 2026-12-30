package service

import (
	"context"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/telemetry"
)

// consumeBatch adds the accepted nodes of one raw batch to the page. It
// reads the visited records and the summaries of the batch with one call
// each. The page stops before the first accepted node for which admit
// returns false, and the next page starts with that node. A node with an
// oversized summary is consumed: admit withholds the summary and returns
// true, and consumeBatch marks the node visited.
func (s *SearchQueryService) consumeBatch(
	ctx context.Context,
	session searchdomain.Session,
	filter searchdomain.AccessFilter,
	hits []searchdomain.RankHit,
	page *pageState,
) error {
	candidates := make([]uuid.UUID, 0, len(hits))
	for _, hit := range hits {
		if !page.seen[hit.NodeID] && !slices.Contains(candidates, hit.NodeID) {
			candidates = append(candidates, hit.NodeID)
		}
	}

	visited, err := s.ports.Sessions.HasVisited(ctx, session.ID, candidates)
	if err != nil {
		return queryFailure(ctx, "read visited nodes", session.ID, err)
	}

	fresh := make([]uuid.UUID, 0, len(candidates))
	for _, candidate := range candidates {
		if !visited[candidate] {
			fresh = append(fresh, candidate)
		}
	}

	summaries, err := s.ports.Summaries.Summaries(ctx, fresh, summaryNameBytes)
	if err != nil {
		return queryFailure(ctx, "read node summaries", session.ID, err)
	}

	byID := make(map[uuid.UUID]node.SummaryResult, len(summaries))
	for _, summary := range summaries {
		byID[summary.NodeID] = summary
	}

	for index, hit := range hits {
		if page.seen[hit.NodeID] || visited[hit.NodeID] {
			page.position = hit.Sort

			continue
		}

		result := byID[hit.NodeID]
		if accepted(result, filter, session.Query.NodeType) &&
			!s.admit(ctx, session.ID, page, result.Summary) {
			page.full, page.pending = true, true

			return nil
		}

		page.seen[hit.NodeID] = true
		page.visited = append(page.visited, hit.NodeID)
		page.position = hit.Sort
		if len(page.results) >= s.settings.MaxResults {
			page.full, page.pending = true, index+1 < len(hits)

			return nil
		}
	}

	return nil
}

// admit adds one accepted summary to the page and reports whether the node
// is consumed. It returns false when the result count or the remaining byte
// budget cannot take the summary. The next page starts with that node. A
// summary larger than the budget of an empty page fits on no page. admit
// withholds that summary and returns true.
func (s *SearchQueryService) admit(
	ctx context.Context,
	sessionID uuid.UUID,
	page *pageState,
	summary node.Summary,
) bool {
	size := ResultBytes(summary)
	if responseReserveBytes+size > s.settings.MaxResponseBytes {
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.result.withheld",
			slog.String("session_id", sessionID.String()),
			slog.String("node_id", summary.ID.String()),
			slog.Int("bytes", size),
			slog.Int("max_response_bytes", s.settings.MaxResponseBytes),
		)

		return true
	}

	if len(page.results) >= s.settings.MaxResults || page.bytes+size > s.settings.MaxResponseBytes {
		return false
	}

	page.results = append(page.results, summary)
	page.resultIDs = append(page.resultIDs, summary.ID)
	page.bytes += size

	return true
}

// accepted requires a current node, a current opaque key that the caller
// keys permit, and the requested node type.
func accepted(result node.SummaryResult, filter searchdomain.AccessFilter, nodeType string) bool {
	if result.Status != node.SummaryFound || !filter.Permits(result.AccessKeys) {
		return false
	}

	return nodeType == "" || result.Summary.NodeType == nodeType
}
