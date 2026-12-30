package ops

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
	"goodkind.io/tack/testenv"
)

// actAsTransactionTimeout bounds every product-store transaction the act-as
// tests run. It matches the deployed default.
const actAsTransactionTimeout = 5 * time.Second

// actAsStores opens the FoundationDB stores under a per-test key prefix and
// clears every key under that prefix when the test ends.
func actAsStores(t *testing.T) *fdbadapter.Stores {
	t.Helper()
	clusterFile := testenv.FoundationDB(t)
	prefixID := uuid.New()
	prefix := append([]byte("tack-test:"), prefixID[:]...)
	fdbadapter.SetTestPrefix(prefix)
	t.Cleanup(func() {
		clearActAsPrefix(t, clusterFile, prefix)
		fdbadapter.SetTestPrefix(nil)
	})
	stores, err := fdbadapter.NewStores(clusterFile, actAsTransactionTimeout)
	if err != nil {
		t.Fatalf("open foundationdb: %v", err)
	}

	return stores
}

// clearActAsPrefix range-clears every key under prefix on its own database
// handle.
func clearActAsPrefix(t *testing.T, clusterFile string, prefix []byte) {
	t.Helper()
	db, err := fdbadapter.Open(clusterFile, actAsTransactionTimeout)
	if err != nil {
		t.Logf("cleanup: open fdb: %v", err)

		return
	}

	end := append(append([]byte(nil), prefix...), 0xFF)
	_, err = db.Transact(func(tr fdb.Transaction) (any, error) {
		tr.ClearRange(fdb.KeyRange{
			Begin: fdb.Key(prefix),
			End:   fdb.Key(end),
		})

		return nil, nil
	})
	if err != nil {
		t.Logf("cleanup: clear range: %v", err)
	}
}

// writeActAsOrg writes a root org node with the store, the way the seed
// command writes one, and seeds the org's node types and property defs.
func writeActAsOrg(t *testing.T, stores *fdbadapter.Stores, slug string) uuid.UUID {
	t.Helper()
	orgID := node.NewOrgID()
	now := clock.Now().UTC()
	props := map[string]json.RawMessage{"slug": actAsJSONString(t, slug)}
	value := &node.Node{
		ID:        orgID,
		OrgID:     orgID,
		NodeType:  "org",
		Name:      slug,
		Props:     props,
		CreatedBy: uuid.Nil,
		UpdatedBy: uuid.Nil,
		CreatedAt: now,
		UpdatedAt: now,
	}
	view := &node.View{
		ID:        orgID,
		OrgID:     orgID,
		NodeType:  "org",
		Name:      slug,
		Props:     props,
		CreatedBy: uuid.Nil,
		UpdatedBy: uuid.Nil,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := stores.Nodes.CreateAtomic(
		actAsFixtureContext(t),
		value,
		view,
		nil,
		[]string{"slug"},
		nil,
		nil,
	); err != nil {
		t.Fatalf("write org %s: %v", slug, err)
	}

	if err := service.NewSeeder(stores.PropertyDefs, stores.NodeTypes).SeedOrg(
		actAsFixtureContext(t),
		orgID,
	); err != nil {
		t.Fatalf("seed org %s: %v", slug, err)
	}

	return orgID
}
