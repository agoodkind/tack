package tools

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain/node"
)

type countingBatchReader struct {
	*fakeReader
	getCalls      int
	getBatchCalls int
}

func (r *countingBatchReader) Get(ctx context.Context, id uuid.UUID) (*node.NodeView, error) {
	r.getCalls++

	return r.fakeReader.Get(ctx, id)
}

func (r *countingBatchReader) GetBatch(
	ctx context.Context,
	nodeIDs []uuid.UUID,
) (map[uuid.UUID]*node.NodeView, error) {
	r.getBatchCalls++

	return r.fakeReader.GetBatch(ctx, nodeIDs)
}

func TestSearchResultViewsUsesSingleBatchCall(t *testing.T) {
	t.Parallel()
	orgID := uuid.Must(uuid.NewV7())
	stored := make(map[uuid.UUID]*node.NodeView, 25)
	results := make([]node.Summary, 0, 25)

	for i := range 25 {
		id := uuid.Must(uuid.NewV7())
		stored[id] = &node.NodeView{
			ID:       id,
			OrgID:    orgID,
			NodeType: "issue",
			Name:     "Issue",
		}
		results = append(results, node.Summary{ID: id, NodeType: "issue", Name: "Issue"})
		_ = i
	}

	reader := &countingBatchReader{
		fakeReader: &fakeReader{views: stored, parents: nil},
	}
	views, err := searchResultViews(t.Context(), reader, results)
	if err != nil {
		t.Fatalf("searchResultViews returned error: %v", err)
	}

	if reader.getCalls != 0 {
		t.Fatalf("searchResultViews made %d Get calls, want 0", reader.getCalls)
	}

	if reader.getBatchCalls != 1 {
		t.Fatalf("searchResultViews made %d GetBatch calls, want 1", reader.getBatchCalls)
	}

	if len(views) != 25 {
		t.Fatalf("searchResultViews returned %d views, want 25", len(views))
	}
}
