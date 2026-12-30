package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/auth"
	"goodkind.io/tack/core/domain/node"
)

// multiParentFixture mirrors the seed shape that exposes the multi-parent
// route: a comment-like type that declares two allowed parents, both scoped
// sequence types under one project.
type multiParentFixture struct {
	binding        NodeTypeBinding
	commentType    *node.Type
	issueType      *node.Type
	issueCommentID uuid.UUID
	epicCommentID  uuid.UUID
	epicID         uuid.UUID
	ctx            context.Context
}

func newMultiParentFixture(t *testing.T) *multiParentFixture {
	t.Helper()
	orgID := uuid.New()
	workspaceID := uuid.New()
	projectID := uuid.New()
	issueID := uuid.New()
	epicID := uuid.New()
	issueCommentID := uuid.New()
	epicCommentID := uuid.New()

	workspaceType, projectType, issueType, epicType, commentType := multiParentTypes()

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
		Name:     "Queue",
		Props: map[string]json.RawMessage{
			"identifier": mustRaw(t, "Q"),
		},
	}
	issue := &node.View{
		ID:       issueID,
		OrgID:    orgID,
		NodeType: "issue",
		Name:     "Issue one",
		Props: map[string]json.RawMessage{
			"sequence": mustRaw(t, 1),
			"scope_id": mustRaw(t, projectID.String()),
		},
	}
	epic := &node.View{
		ID:       epicID,
		OrgID:    orgID,
		NodeType: "epic",
		Name:     "Epic two",
		Props: map[string]json.RawMessage{
			"sequence": mustRaw(t, 2),
			"scope_id": mustRaw(t, projectID.String()),
		},
	}
	issueComment := &node.View{
		ID:       issueCommentID,
		OrgID:    orgID,
		NodeType: "comment",
		Name:     "On the issue",
	}
	epicComment := &node.View{
		ID:       epicCommentID,
		OrgID:    orgID,
		NodeType: "comment",
		Name:     "On the epic",
	}

	reader := &resolverReader{
		views: map[uuid.UUID]*node.View{
			workspaceID:    workspace,
			projectID:      project,
			issueID:        issue,
			epicID:         epic,
			issueCommentID: issueComment,
			epicCommentID:  epicComment,
		},
		workspaces: []*node.View{workspace},
		parents: map[uuid.UUID]uuid.UUID{
			projectID:      workspaceID,
			issueID:        projectID,
			epicID:         projectID,
			issueCommentID: issueID,
			epicCommentID:  epicID,
		},
	}
	repo := &sequenceNodeRepo{
		fakeNodeRepo: &fakeNodeRepo{
			scopeChildren: map[string][]*node.Node{
				"workspace:slug:\"main\"": {{ID: workspaceID, OrgID: orgID, NodeType: "workspace"}},
				"project:identifier:\"Q\"": {
					{
						ID:       projectID,
						OrgID:    orgID,
						NodeType: "project",
						Props:    map[string]json.RawMessage{},
					},
				},
			},
		},
		holders: map[string]uuid.UUID{
			"reference:Q-1": issueID,
			"reference:Q-2": epicID,
		},
	}
	nodeTypes := []*node.Type{workspaceType, projectType, issueType, epicType, commentType}
	resolver := NewResolver(repo, reader, &fakeMembers{orgIDs: []uuid.UUID{orgID}}, nodeTypes)
	binding := NodeTypeBinding{
		NodeSvc:      nil,
		Reader:       reader,
		PropertyDefs: &fakePropertyDefs{},
		Resolver:     resolver,
		Users:        nil,
	}
	ctx := audit.WithScopeBuilder(auth.WithUser(context.Background(), uuid.New()))

	return &multiParentFixture{
		binding:        binding,
		commentType:    commentType,
		issueType:      issueType,
		issueCommentID: issueCommentID,
		epicCommentID:  epicCommentID,
		epicID:         epicID,
		ctx:            ctx,
	}
}
