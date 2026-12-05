package foundationdb_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/internal/adapters/foundationdb"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/testenv"
)

func TestAuditRevisionSurvivesNodeDeletion(t *testing.T) {
	cluster := testenv.FoundationDB(t)
	database, err := fdbadapter.Open(cluster, strictTestTransactionTimeout)
	if err != nil {
		t.Fatalf("open FoundationDB: %v", err)
	}

	prefixID := uuid.New()
	prefix := append([]byte("tack-test:audit-revision:"), prefixID[:]...)
	fdbadapter.SetTestPrefix(prefix)
	t.Cleanup(func() {
		clearStrictTestPrefix(t, database, prefix)
		fdbadapter.SetTestPrefix(nil)
	})

	stores, err := fdbadapter.NewStores(cluster, strictTestTransactionTimeout, nil)
	if err != nil {
		t.Fatalf("open FoundationDB stores: %v", err)
	}

	ctx := relationPageContext(t)
	if err := stores.RequireRevisionAudit(ctx); err == nil {
		t.Fatal("starting TiDB writers before cutover should fail")
	}

	if err := stores.EnableRevisionAudit(ctx); err != nil {
		t.Fatalf("activate revision audit: %v", err)
	}

	if err := stores.RequireRevisionAudit(ctx); err != nil {
		t.Fatalf("read revision activation: %v", err)
	}

	orgID, nodeID, actorID := uuid.New(), uuid.New(), uuid.New()
	current, view := relationPageCandidate(nodeID, orgID, actorID, "work", nil, time.Now().UTC())
	current.Name = "private original title"
	view.Name = current.Name
	if err := stores.Nodes.Set(ctx, &current, &view); err != nil {
		t.Fatalf("write node: %v", err)
	}

	current.Name = "private edited title"
	view.Name = current.Name
	if err := stores.Nodes.Set(ctx, &current, &view); err != nil {
		t.Fatalf("edit node: %v", err)
	}

	if err := stores.Nodes.Delete(ctx, orgID, nodeID); err != nil {
		t.Fatalf("delete node: %v", err)
	}

	if deleted, err := stores.Nodes.Get(ctx, orgID, nodeID); deleted != nil || err != nil {
		t.Fatalf("read deleted node: %v, %v", deleted, err)
	}

	entries, err := stores.OpsOutbox.ReadOutboxFrom(ctx, nil, 4)
	if err != nil || len(entries) != 3 {
		t.Fatalf("outbox contains %d entries after three edits: %v", len(entries), err)
	}

	digests := make([]audit.Delta, 0, len(entries))

	for _, entry := range entries {
		if bytes.Contains(entry.Event, []byte("private")) {
			t.Fatal("outbox includes the node title")
		}

		var event audit.Event
		if err := json.Unmarshal(entry.Event, &event); err != nil {
			t.Fatalf("decode outbox event: %v", err)
		}

		if err := audit.ValidateEvent(event); err != nil {
			t.Fatalf("validate outbox event: %v", err)
		}

		if event.Context.AuditFormatVersion != audit.AuditFormatRevision || event.Delta == nil {
			t.Fatalf("outbox event does not identify a revision: %s", entry.Event)
		}

		digests = append(digests, *event.Delta)
	}

	if digests[0].BeforeSHA256 != "" || digests[2].AfterSHA256 != "" ||
		digests[0].AfterSHA256 != digests[1].BeforeSHA256 ||
		digests[1].AfterSHA256 != digests[2].BeforeSHA256 {
		t.Fatalf("create, update and delete revision digests: %+v", digests)
	}

	assertStoredRevision(t, stores, orgID, digests[0].AfterSHA256, "private original title")
	assertStoredRevision(t, stores, orgID, digests[1].AfterSHA256, "private edited title")
}

func assertStoredRevision(
	t *testing.T,
	stores *fdbadapter.Stores,
	orgID uuid.UUID,
	digest string,
	name string,
) {
	t.Helper()
	data, err := stores.ReadRevision(t.Context(), orgID, digest)
	if err != nil {
		t.Fatalf("read revision: %v", err)
	}

	var revision struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &revision); err != nil || revision.Name != name {
		t.Fatalf("read revision %s name = %q, want %q: %v", digest, revision.Name, name, err)
	}
}
