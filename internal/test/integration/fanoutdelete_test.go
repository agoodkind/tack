package integration

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/service"
)

const overflowEdgeCount = node.MutationEdgeLimit + 5

// TestOutgoingOverflowUpdatesAndDeletesInChunks verifies that a node with more
// than node.MutationEdgeLimit outgoing relationships sets OutgoingOverflow on
// ReadMutationSnapshot, preserves ParentID for updates, deletes through a
// chunked subtree delete job, and supports paged relationship and view scans.
func TestOutgoingOverflowUpdatesAndDeletesInChunks(t *testing.T) {
	env := SetupTestEnv(t)
	actorID := uuid.Must(uuid.NewV7())
	projectID := createTestProject(t, env)
	sourceID := createTestIssue(t, env, projectID, "High outgoing fanout")
	targets := make([]uuid.UUID, 0, overflowEdgeCount)

	for i := range overflowEdgeCount {
		targetID := createTestIssue(t, env, projectID, fmt.Sprintf("Target %d", i))
		targets = append(targets, targetID)
		if err := env.NodeSvc.AddRelationship(
			env.Ctx,
			&node.Relationship{
				OrgID:        env.OrgID,
				SourceID:     sourceID,
				RelationType: "relates_to",
				TargetID:     targetID,
				CreatedBy:    actorID,
			},
		); err != nil {
			t.Fatalf("add relates_to edge %d: %v", i, err)
		}
	}

	bySource, err := env.Stores.Relationships.ListBySource(
		env.Ctx,
		env.OrgID,
		sourceID,
		"relates_to",
	)
	if err != nil {
		t.Fatalf("ListBySource: %v", err)
	}

	if len(bySource) != overflowEdgeCount {
		t.Fatalf("ListBySource returned %d edges, want %d", len(bySource), overflowEdgeCount)
	}

	streamed := 0
	ch, err := env.Stores.Views.Stream(
		env.Ctx,
		node.NodeListQuery{
			OrgID:            env.OrgID,
			NodeType:         "issue",
			BySourceRelation: &node.RelationScan{NodeID: sourceID, RelationType: "relates_to"},
		},
	)
	if err != nil {
		t.Fatalf("ViewStore.Stream: %v", err)
	}

	for item := range ch {
		if item.Err != nil {
			t.Fatalf("ViewStore.Stream item error: %v", item.Err)
		}

		streamed++
	}

	if streamed != overflowEdgeCount {
		t.Fatalf("ViewStore.Stream yielded %d views, want %d", streamed, overflowEdgeCount)
	}

	snapshot, _, err := env.Stores.Nodes.ReadMutationSnapshot(env.Ctx, env.OrgID, sourceID)
	if err != nil {
		t.Fatalf("ReadMutationSnapshot: %v", err)
	}

	if !snapshot.OutgoingOverflow {
		t.Fatal("ReadMutationSnapshot OutgoingOverflow = false, want true")
	}

	if snapshot.ParentID != projectID {
		t.Fatalf("ReadMutationSnapshot ParentID = %s, want %s", snapshot.ParentID, projectID)
	}

	updatedName := "Updated high outgoing fanout"
	if _, err := env.NodeSvc.Update(
		env.Ctx,
		service.UpdateInput{
			NodeID:  sourceID,
			ActorID: actorID,
			Name:    &updatedName,
		},
	); err != nil {
		t.Fatalf("Update high-outgoing node: %v", err)
	}

	result, err := env.NodeSvc.Delete(env.Ctx, sourceID, actorID)
	if err != nil {
		t.Fatalf("Delete high-outgoing node: %v", err)
	}

	if result.JobID == uuid.Nil {
		t.Fatal("Delete used single-transaction path instead of starting a chunked delete job")
	}

	if result.State != node.SubtreeDeleteFinished {
		if _, err := env.NodeSvc.ResumeSubtreeDeletes(env.Ctx, 0); err != nil {
			t.Fatalf("ResumeSubtreeDeletes: %v", err)
		}
	}

	remaining, err := env.Stores.Relationships.ListBySource(env.Ctx, env.OrgID, sourceID, "")
	if err != nil {
		t.Fatalf("ListBySource after delete: %v", err)
	}

	if len(remaining) != 0 {
		t.Fatalf("ListBySource after delete returned %d edges, want 0", len(remaining))
	}

	_ = targets
}
