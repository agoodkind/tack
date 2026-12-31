package integration_test

import (
	"testing"

	"goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/testenv"
)

// Tack checks for a revision audit marker in FoundationDB before startup.
func serverCluster(t *testing.T) string {
	t.Helper()
	cluster := testenv.FreshFoundationDB(t)
	stores, err := foundationdb.NewStores(cluster, seedTransactionTimeout)
	if err != nil {
		t.Fatal(err)
	}

	if err := stores.EnableRevisionAudit(t.Context()); err != nil {
		t.Fatal(err)
	}

	return cluster
}
