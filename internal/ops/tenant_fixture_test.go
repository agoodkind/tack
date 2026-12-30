package ops

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/service"
)

// actAsFixtureContext returns the test context with an audit operation of a
// system actor for the fixture writes.
func actAsFixtureContext(t *testing.T) context.Context {
	t.Helper()
	operation, err := audit.NewMutationOperation(
		audit.Actor{
			Type:          audit.ActorSystem,
			ID:            uuid.New(),
			Email:         "",
			Name:          "act-as fixture",
			SessionID:     "",
			IP:            "",
			UserAgent:     "",
			RequestID:     "",
			APITokenLabel: "",
		},
		audit.SourceSystem,
		"act-as-fixture",
	)
	if err != nil {
		t.Fatalf("create the fixture audit operation: %v", err)
	}

	attached, err := audit.WithMutationContext(t.Context(), operation)
	if err != nil {
		t.Fatalf("attach the fixture audit operation: %v", err)
	}

	return attached
}

// createActAsScope creates a workspace or project through the node service.
// A project also gets an identifier for its issue references.
func createActAsScope(
	t *testing.T,
	nodes *service.NodeService,
	typeKey string,
	name string,
	parentID uuid.UUID,
) uuid.UUID {
	t.Helper()
	props := map[string]json.RawMessage{"slug": actAsJSONString(t, strings.ToLower(name))}
	if typeKey == "project" {
		props["identifier"] = actAsJSONString(t, strings.ToUpper(name))
	}

	created, err := nodes.Create(
		actAsFixtureContext(t),
		service.CreateInput{
			ParentID:               parentID,
			ScopeID:                parentID,
			NodeTypeKey:            typeKey,
			Name:                   name,
			Props:                  props,
			Relationships:          nil,
			ActorID:                uuid.New(),
			IdempotencyKey:         "",
			IdempotencyFingerprint: "",
			IdempotencySource:      "",
		},
	)
	if err != nil {
		t.Fatalf("create %s %s: %v", typeKey, name, err)
	}

	return created.View.ID
}

func actAsJSONString(t *testing.T, value string) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode %q: %v", value, err)
	}

	return encoded
}

// actAsOutboxRows reads every row in the FoundationDB operator outbox under
// the test's key prefix. The store writes a staged user row there inside the
// create transaction.
func actAsOutboxRows(t *testing.T, stores *fdbadapter.Stores) []audit.Event {
	t.Helper()
	entries, err := stores.OpsOutbox.ReadOutboxFrom(context.WithoutCancel(t.Context()), nil, 100)
	if err != nil {
		t.Fatalf("read the foundationdb outbox: %v", err)
	}

	rows := make([]audit.Event, 0, len(entries))
	for _, entry := range entries {
		var event audit.Event
		if err := json.Unmarshal(entry.Event, &event); err != nil {
			t.Fatalf("decode the outbox row: %v", err)
		}

		rows = append(rows, event)
	}

	return rows
}

// actAsIssues lists the issue nodes in orgID through the node reader.
func actAsIssues(t *testing.T, stores *fdbadapter.Stores, orgID uuid.UUID) []*node.View {
	t.Helper()
	views, err := stores.Views.List(
		t.Context(),
		node.ListQuery{OrgID: orgID, NodeType: "issue"},
	)
	if err != nil {
		t.Fatalf("list issues in org %s: %v", orgID, err)
	}

	return views
}
