package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/domain/node"
)

func TestNormalizeCreatePropsCanonicalizesStateAlias(t *testing.T) {
	orgID := uuid.New()
	workspaceID := uuid.New()
	projectID := uuid.New()
	stateID := uuid.New()
	workspace := &node.View{
		ID:       workspaceID,
		OrgID:    orgID,
		NodeType: "workspace",
		Name:     "Main",
		Props:    map[string]json.RawMessage{"slug": mustRaw(t, "main")},
	}
	project := &node.View{
		ID:       projectID,
		OrgID:    orgID,
		NodeType: "project",
		Name:     "Clyde",
		Props: map[string]json.RawMessage{
			"identifier": mustRaw(t, "CLYDE"),
		},
	}
	state := &node.View{
		ID:       stateID,
		OrgID:    orgID,
		NodeType: "state",
		Name:     "Done",
	}
	reader := &resolverReader{
		views: map[uuid.UUID]*node.View{
			workspaceID: workspace,
			projectID:   project,
			stateID:     state,
		},
		workspaces: []*node.View{workspace},
		parents:    map[uuid.UUID]uuid.UUID{projectID: workspaceID, stateID: projectID},
	}
	repo := &fakeNodeRepo{
		scopeChildren: map[string][]*node.Node{
			"project:identifier:\"CLYDE\"": {
				{
					ID:       projectID,
					OrgID:    orgID,
					NodeType: "project",
					Props:    map[string]json.RawMessage{},
				},
			},
		},
	}
	projectType := &node.Type{
		TypeKey:      "project",
		Slug:         "project",
		CanLiveUnder: []string{"workspace"},
		Reference: node.ReferenceConfig{
			Strategy: node.ReferenceDirectProperty,
			Property: "identifier",
		},
	}
	stateType := &node.Type{
		TypeKey:      "state",
		Slug:         "state",
		CanLiveUnder: []string{"project"},
		Reference: node.ReferenceConfig{
			Strategy: node.ReferenceScopedProperty,
			Property: "name",
		},
	}
	issueType := &node.Type{
		TypeKey:  "issue",
		Slug:     "issue",
		Features: node.Features{node.FeatureHasWorkflowStates},
	}
	resolver := &Resolver{
		nodes:             repo,
		reader:            reader,
		members:           &fakeMembers{orgIDs: []uuid.UUID{orgID}},
		entryPointTypeKey: "workspace",
		entryPointSlug:    "workspace",
		typeIndex: map[string]*node.Type{
			"project": projectType,
			"state":   stateType,
			"issue":   issueType,
		},
	}
	props, parentID, _, err := normalizeCreateProps(
		auth.WithUser(context.Background(), uuid.New()),
		NodeTypeBinding{
			Reader: reader,
			PropertyDefs: &fakePropertyDefs{
				defs: []*node.PropertyDef{
					{
						Name:                   "state_id",
						Type:                   node.PropertyTypeUUID,
						AppliesToFeatures:      []string{node.FeatureHasWorkflowStates},
						ReferenceTargetTypeKey: "state",
					},
				},
			},
			Resolver: resolver,
		},
		issueType,
		orgID,
		projectID,
		map[string]json.RawMessage{"state": mustRaw(t, "Done")},
	)
	if err != nil {
		t.Fatalf("normalizeCreateProps(state alias): %v", err)
	}

	if parentID != projectID {
		t.Fatalf("parentID = %s, want %s", parentID, projectID)
	}

	if _, ok := props["state"]; ok {
		t.Fatalf("normalized props should not contain raw state alias: %+v", props)
	}

	got := rawUUID(props, "state_id")
	if got != stateID {
		t.Fatalf("normalizeCreateProps(state alias): got %s want %s", got, stateID)
	}
}
