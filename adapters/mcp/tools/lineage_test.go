package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
)

func TestIdentifierForUsesAncestorProjectWhenScopeIDMissing(t *testing.T) {
	orgID := uuid.New()
	projectID := uuid.New()
	epicID := uuid.New()
	issueID := uuid.New()
	project := &node.View{
		ID:       projectID,
		OrgID:    orgID,
		NodeType: "project",
		Name:     "Tack",
		Props:    map[string]json.RawMessage{"identifier": mustRaw(t, "TACK")},
	}
	epic := &node.View{
		ID:       epicID,
		OrgID:    orgID,
		NodeType: "epic",
		Name:     "Resolver work",
		Props: map[string]json.RawMessage{
			"sequence": mustRaw(t, 12),
		},
	}
	issue := &node.View{
		ID:       issueID,
		OrgID:    orgID,
		NodeType: "issue",
		Name:     "Fix round-trip",
		Props: map[string]json.RawMessage{
			"sequence": mustRaw(t, 64),
		},
	}
	reader := &fakeReader{
		views:   map[uuid.UUID]*node.View{projectID: project, epicID: epic, issueID: issue},
		parents: map[uuid.UUID]uuid.UUID{epicID: projectID, issueID: epicID},
	}
	rc := newRenderCtxWithTypes(
		context.Background(),
		reader,
		nil,
		map[string]*node.Type{
			"project": {
				TypeKey: "project",
				Reference: node.ReferenceConfig{
					Strategy: node.ReferenceDirectProperty,
					Property: "identifier",
				},
			},
			"issue": {
				TypeKey: "issue",
				Reference: node.ReferenceConfig{
					Strategy: node.ReferenceScopedSequence,
					Property: "sequence",
				},
			},
		},
	)
	ident := identifierFor(issue, rc)
	if ident != "TACK-64" {
		t.Fatalf("identifierFor(issue): got %q want %q", ident, "TACK-64")
	}
}

func TestIdentifierForRendersScopedStateReference(t *testing.T) {
	orgID := uuid.New()
	projectID := uuid.New()
	stateID := uuid.New()
	project := &node.View{
		ID:       projectID,
		OrgID:    orgID,
		NodeType: "project",
		Name:     "Clyde",
		Props:    map[string]json.RawMessage{"identifier": mustRaw(t, "CLYDE")},
	}
	state := &node.View{
		ID:       stateID,
		OrgID:    orgID,
		NodeType: "state",
		Name:     "In Progress",
	}
	reader := &fakeReader{
		views:   map[uuid.UUID]*node.View{projectID: project, stateID: state},
		parents: map[uuid.UUID]uuid.UUID{stateID: projectID},
	}
	rc := newRenderCtxWithTypes(
		context.Background(),
		reader,
		nil,
		map[string]*node.Type{
			"project": {
				TypeKey: "project",
				Reference: node.ReferenceConfig{
					Strategy: node.ReferenceDirectProperty,
					Property: "identifier",
				},
			},
			"state": {
				TypeKey: "state",
				Reference: node.ReferenceConfig{
					Strategy: node.ReferenceScopedProperty,
					Property: "name",
				},
			},
		},
	)
	ident := identifierFor(state, rc)
	if ident != "CLYDE::In Progress" {
		t.Fatalf("identifierFor(state): got %q want %q", ident, "CLYDE::In Progress")
	}

	body, renderErr := renderNode(rc, state)
	if renderErr != nil {
		t.Fatal(renderErr)
	}

	if !strings.Contains(body, "CLYDE::In Progress") {
		t.Fatalf("renderNode(state) should contain scoped identifier, got:\n%s", body)
	}
}
