package integration

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// TestViewStoreGetBatchReadsPageInOneTransaction creates 105 nodes and verifies
// that ViewStore.GetBatch reads a 25-node page in one FoundationDB transaction,
// omits missing nodes without failing, and splits 105 nodes across two bounded
// read transactions.
func TestViewStoreGetBatchReadsPageInOneTransaction(t *testing.T) {
	env := SetupTestEnv(t)
	projectID := createTestProject(t, env)
	ids := make([]uuid.UUID, 0, 105)

	for i := range 105 {
		ids = append(ids, createTestIssue(t, env, projectID, fmt.Sprintf("Batch %d", i)))
	}

	missingID := uuid.Must(uuid.NewV7())
	pageIDs := append(append([]uuid.UUID{}, ids[:24]...), missingID, ids[0])

	before := fdbTransactionCount(t)
	views, err := env.Stores.Views.GetBatch(env.Ctx, pageIDs)
	if err != nil {
		t.Fatalf("GetBatch 25-node page: %v", err)
	}

	if transactions := fdbTransactionCount(t) - before; transactions != 1 {
		t.Fatalf("GetBatch 25-node page used %d FoundationDB transactions, want 1", transactions)
	}

	if len(views) != 24 {
		t.Fatalf("GetBatch returned %d views, want 24", len(views))
	}

	if _, exists := views[missingID]; exists {
		t.Fatalf("GetBatch returned unexpected view for missing node %s", missingID)
	}

	beforeLarge := fdbTransactionCount(t)
	allViews, err := env.Stores.Views.GetBatch(env.Ctx, ids)
	if err != nil {
		t.Fatalf("GetBatch 105 nodes: %v", err)
	}

	if transactions := fdbTransactionCount(t) - beforeLarge; transactions != 2 {
		t.Fatalf("GetBatch 105 nodes used %d FoundationDB transactions, want 2", transactions)
	}

	if len(allViews) != len(ids) {
		t.Fatalf("GetBatch 105 nodes returned %d views, want %d", len(allViews), len(ids))
	}
}
