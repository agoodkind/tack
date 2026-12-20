package integration_test

import (
	"bytes"
	"encoding/hex"
	"testing"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/testenv"
)

// readBackend provides a read lifecycle store with controls for lease expiry and outbox reads.
type readBackend struct {
	name  string
	store audit.ReadLifecycle
	// expire makes the lease and admission deadlines of eventIDs pass.
	expire func(t *testing.T, eventIDs ...uuid.UUID)
	// agePublished moves publication times before the receipt retention cutoff.
	// The FoundationDB control also requires the receipt of eventID to have a
	// publication time and a cleanup key.
	agePublished func(t *testing.T, eventID uuid.UUID)
	// terminal returns the outbox events of eventID.
	terminal func(t *testing.T, eventID uuid.UUID) []audit.Event
	// childEnv returns the environment a child process uses to open the store.
	childEnv func() []string
	// clusterFile is the FoundationDB cluster file the relay uses to open the store.
	// It is empty for the YugabyteDB store.
	clusterFile string
}

// readBackends returns the FoundationDB read store.
func readBackends(t *testing.T) []*readBackend {
	t.Helper()
	return []*readBackend{foundationDBReadBackend(t)}
}

// foundationDBReadBackend opens the product read store with a new test prefix and the wall clock.
// Its expire control waits 31 seconds in real time. Its agePublished control rewrites
// one receipt and its cleanup key under the test prefix.
func foundationDBReadBackend(t *testing.T) *readBackend {
	t.Helper()
	clusterFile := testenv.FoundationDB(t)
	identity := uuid.New()
	prefix := append([]byte("tack-test:"), identity[:]...)
	fdbadapter.SetTestPrefix(prefix)
	stores, err := fdbadapter.NewStores(clusterFile, 5*time.Second)
	if err != nil {
		t.Fatalf("open FoundationDB stores: %v", err)
	}

	t.Cleanup(func() { clearReadPrefix(t, clusterFile, prefix) })

	return &readBackend{
		name:  "foundationdb",
		store: stores.AuditReads(clock.Wall{}),
		expire: func(t *testing.T, _ ...uuid.UUID) {
			t.Helper()
			waitForReadLeases(t)
		},
		agePublished: func(t *testing.T, eventID uuid.UUID) {
			t.Helper()
			ageFoundationDBReceipt(t, clusterFile, prefix, eventID)
		},
		terminal: func(t *testing.T, eventID uuid.UUID) []audit.Event {
			t.Helper()
			entries, err := stores.OpsOutbox.ReadOutboxFrom(t.Context(), nil, 10000)
			if err != nil {
				t.Fatalf("read the FoundationDB outbox: %v", err)
			}

			messages := make([][]byte, 0, len(entries))
			for _, entry := range entries {
				messages = append(messages, entry.Event)
			}

			return outboxEvents(t, messages, eventID)
		},
		childEnv: func() []string {
			return []string{
				readChildBackendVariable + "=foundationdb",
				readChildClusterVariable + "=" + clusterFile,
				readChildPrefixVariable + "=" + hex.EncodeToString(prefix),
			}
		},
		clusterFile: clusterFile,
	}
}

// clearReadPrefix deletes the test keys and resets the FoundationDB test prefix.
func clearReadPrefix(t *testing.T, clusterFile string, prefix []byte) {
	t.Helper()
	defer fdbadapter.SetTestPrefix(nil)
	database, err := fdbadapter.Open(clusterFile, 5*time.Second)
	if err != nil {
		t.Logf("cleanup: open FoundationDB: %v", err)
		return
	}

	end := append(bytes.Clone(prefix), 0xFF)
	if _, err := database.Transact(func(tr fdb.Transaction) (any, error) {
		tr.ClearRange(fdb.KeyRange{
			Begin: fdb.Key(prefix),
			End:   fdb.Key(end),
		})

		return nil, nil
	}); err != nil {
		t.Logf("cleanup: clear the test prefix: %v", err)
	}
}
