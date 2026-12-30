package integration

import (
	"encoding/json"
	"expvar"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/testenv"
)

const benchIssueCount = 50

type benchFixture struct {
	stores    *fdbadapter.Stores
	orgID     uuid.UUID
	projectID uuid.UUID
	issueIDs  []uuid.UUID
	anchorID  uuid.UUID
}

func setupBenchFixture(b *testing.B) *benchFixture {
	b.Helper()
	clusterFile := testenv.FoundationDB(b)
	stores, err := fdbadapter.NewStores(clusterFile, 5*time.Second)
	if err != nil {
		b.Fatalf("open FoundationDB stores: %v", err)
	}

	prefixID := uuid.Must(uuid.NewV7())
	prefix := append([]byte("tack-bench:"), prefixID[:]...)
	fdbadapter.SetTestPrefix(prefix)
	b.Cleanup(func() {
		fdbadapter.SetTestPrefix(nil)
	})

	orgID := uuid.Must(uuid.NewV7())
	projectID := uuid.Must(uuid.NewV7())
	ctx := WithTestOperation(b, b.Context())
	now := time.Now().UTC()

	issueIDs := make([]uuid.UUID, 0, benchIssueCount)
	scopeRaw, _ := json.Marshal(projectID.String())

	for i := range benchIssueCount {
		id := uuid.Must(uuid.NewV7())
		record := &node.Node{
			ID:        id,
			OrgID:     orgID,
			NodeType:  "issue",
			Name:      fmt.Sprintf("Bench issue %d", i),
			Props:     map[string]json.RawMessage{"scope_id": scopeRaw},
			CreatedBy: orgID,
			UpdatedBy: orgID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		view := &node.NodeView{
			ID:        id,
			OrgID:     orgID,
			NodeType:  "issue",
			Name:      record.Name,
			Props:     record.Props,
			CreatedBy: orgID,
			UpdatedBy: orgID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := stores.Nodes.CreateAtomic(
			ctx,
			record,
			view,
			nil,
			[]string{"scope_id"},
			nil,
			nil,
		); err != nil {
			b.Fatalf("create benchmark issue %d: %v", i, err)
		}

		issueIDs = append(issueIDs, id)
	}

	anchorID := issueIDs[0]
	for i := 1; i < len(issueIDs); i++ {
		rel := &node.Relationship{
			OrgID:        orgID,
			SourceID:     anchorID,
			RelationType: "relates_to",
			TargetID:     issueIDs[i],
			CreatedBy:    orgID,
			CreatedAt:    now,
			Props:        nil,
		}
		if err := stores.Relationships.Add(ctx, rel); err != nil {
			b.Fatalf("add benchmark relationship %d: %v", i, err)
		}
	}

	return &benchFixture{
		stores:    stores,
		orgID:     orgID,
		projectID: projectID,
		issueIDs:  issueIDs,
		anchorID:  anchorID,
	}
}

func benchFDBTxCount(b *testing.B) int64 {
	b.Helper()
	counter, ok := expvar.Get("tack_fdb_tx_total").(*expvar.Int)
	if !ok {
		b.Fatal("expvar tack_fdb_tx_total is not registered")
	}

	return counter.Value()
}

func BenchmarkFDBViewGet(b *testing.B) {
	fx := setupBenchFixture(b)
	ctx := b.Context()
	targetID := fx.issueIDs[0]

	b.ReportAllocs()
	before := benchFDBTxCount(b)
	b.ResetTimer()

	for b.Loop() {
		if _, err := fx.stores.Views.Get(ctx, targetID); err != nil {
			b.Fatalf("ViewStore.Get: %v", err)
		}
	}

	b.StopTimer()
	b.ReportMetric(float64(benchFDBTxCount(b)-before)/float64(b.N), "fdb_tx/op")
}

func BenchmarkFDBViewListPage25(b *testing.B) {
	fx := setupBenchFixture(b)
	ctx := b.Context()
	scopeRaw, _ := json.Marshal(fx.projectID.String())
	query := node.NodeListQuery{
		OrgID:      fx.orgID,
		NodeType:   "issue",
		ByProperty: &node.PropertyMatch{PropName: "scope_id", Value: scopeRaw},
		Limit:      25,
	}

	b.ReportAllocs()
	before := benchFDBTxCount(b)
	b.ResetTimer()

	for b.Loop() {
		if _, err := fx.stores.Views.ListPage(ctx, query); err != nil {
			b.Fatalf("ViewStore.ListPage: %v", err)
		}
	}

	b.StopTimer()
	b.ReportMetric(float64(benchFDBTxCount(b)-before)/float64(b.N), "fdb_tx/op")
}

func BenchmarkFDBRelationshipListBySource(b *testing.B) {
	fx := setupBenchFixture(b)
	ctx := b.Context()

	b.ReportAllocs()
	before := benchFDBTxCount(b)
	b.ResetTimer()

	for b.Loop() {
		if _, err := fx.stores.Relationships.ListBySource(
			ctx,
			fx.orgID,
			fx.anchorID,
			"relates_to",
		); err != nil {
			b.Fatalf("RelationshipStore.ListBySource: %v", err)
		}
	}

	b.StopTimer()
	b.ReportMetric(float64(benchFDBTxCount(b)-before)/float64(b.N), "fdb_tx/op")
}
