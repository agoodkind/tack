package foundationdb_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/testenv"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func TestDecodeIdempotencyRecordLegacyUUID(t *testing.T) {
	nodeID := uuid.New()
	raw, _ := nodeID.MarshalBinary()

	record, err := lookupStoredRecord(t, "legacy", raw)
	if err != nil {
		t.Fatalf("decode legacy: %v", err)
	}

	if record.Key != "legacy" || record.NodeID != nodeID || record.Fingerprint != "" {
		t.Fatalf("legacy record = %+v", record)
	}
}

func TestDecodeIdempotencyRecordJSON(t *testing.T) {
	nodeID := uuid.New()
	createdAt := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	raw, err := json.Marshal(node.IdempotencyRecord{
		NodeID:      nodeID,
		Fingerprint: "abc123",
		CreatedAt:   createdAt,
		Source:      "mcp",
	})
	if err != nil {
		t.Fatalf("marshal record: %v", err)
	}

	record, err := lookupStoredRecord(t, "new", raw)
	if err != nil {
		t.Fatalf("decode json: %v", err)
	}

	if record.Key != "new" || record.NodeID != nodeID || record.Fingerprint != "abc123" ||
		record.Source != "mcp" {
		t.Fatalf("json record = %+v", record)
	}
}

func openRecordDatabase(t *testing.T) fdb.Database {
	t.Helper()
	database, err := fdbadapter.Open(testenv.FoundationDB(t), testTransactionTimeout)
	if err != nil {
		t.Fatal(err)
	}

	prefixID := uuid.Must(uuid.NewV7())
	prefix := append([]byte("tack-test:records:"), prefixID[:]...)
	fdbadapter.SetTestPrefix(prefix)
	t.Cleanup(func() {
		clearStrictTestPrefix(t, database, prefix)
		fdbadapter.SetTestPrefix(nil)
	})

	return database
}

func lookupStoredRecord(t *testing.T, key string, raw []byte) (*node.IdempotencyRecord, error) {
	t.Helper()
	database := openRecordDatabase(t)
	orgID := uuid.Must(uuid.NewV7())
	transaction, err := database.CreateTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Cancel()
	transaction.Set(
		relationListFixtureKey(tuple.Tuple{
			"idempotency_key",
			orgID.String(),
			key,
		}),
		raw,
	)
	if err := transaction.Commit().Get(); err != nil {
		t.Fatal(err)
	}

	return fdbadapter.NewNodeStore(
		database,
		clock.Wall{},
	).LookupIdempotencyKey(
		t.Context(),
		orgID,
		key,
	)
}
