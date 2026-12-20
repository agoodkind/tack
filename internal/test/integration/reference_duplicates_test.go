package integration

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/clock"
	"goodkind.io/tack/internal/domain/node"
	"goodkind.io/tack/internal/ops"
)

func TestReferenceDuplicatesAreRegistered(t *testing.T) {
	operations := ops.List()
	if !hasOperation(operations, "reference.duplicates") {
		t.Fatal("reference.duplicates is not registered")
	}

	if !hasOperation(operations, "repair.sequence_scope_ids") {
		t.Fatal("repair.sequence_scope_ids is not registered")
	}
}

func TestFindDuplicateReferencesReportsLegacyCollision(t *testing.T) {
	env := SetupTestEnv(t)
	registerOpsOrg(t, env)
	actor := uuid.New()
	workspace := mustCreateScope(t, env, "workspace", "Main", env.OrgID, env.OrgID, actor)
	project := mustCreateScope(t, env, "project", "Fan", workspace.ID, workspace.ID, actor)

	epic := mustCreateLegacyReference(t, env, "epic", "Epic one", project.ID)
	issue := mustCreateLegacyReference(t, env, "issue", "Issue one", project.ID)

	duplicates, err := ops.FindDuplicateReferences(env.Ctx, env.Ops)
	if err != nil {
		t.Fatalf("FindDuplicateReferences: %v", err)
	}

	if len(duplicates) != 1 {
		t.Fatalf("duplicate groups = %d, want 1; groups = %+v", len(duplicates), duplicates)
	}

	group := duplicates[0]
	if group.TemplateName != "reference" || group.Encoded != "FAN-1" {
		t.Fatalf("group = %+v, want reference FAN-1", group)
	}

	if len(group.NodeIDs) != 2 {
		t.Fatalf("group nodes = %d, want 2", len(group.NodeIDs))
	}

	if !containsUUID(group.NodeIDs, epic.ID) || !containsUUID(group.NodeIDs, issue.ID) {
		t.Fatalf("group nodes = %v, want %s and %s", group.NodeIDs, epic.ID, issue.ID)
	}
}

func TestFindDuplicateReferencesReturnsEmptyGroupsWithoutCollisions(t *testing.T) {
	env := SetupTestEnv(t)
	registerOpsOrg(t, env)
	actor := uuid.New()
	workspace := mustCreateScope(t, env, "workspace", "Main", env.OrgID, env.OrgID, actor)
	_ = mustCreateScope(t, env, "project", "Fan", workspace.ID, workspace.ID, actor)

	duplicates, err := ops.FindDuplicateReferences(env.Ctx, env.Ops)
	if err != nil {
		t.Fatalf("FindDuplicateReferences: %v", err)
	}

	if len(duplicates) != 0 {
		t.Fatalf("duplicate groups = %d, want 0; groups = %+v", len(duplicates), duplicates)
	}
}

func registerOpsOrg(t *testing.T, env *TestEnv) {
	t.Helper()
	userID := uuid.New()
	if _, err := env.Ops.TiDB.ExecContext(
		env.Ctx,
		"INSERT INTO tack.users (id, email, display_name) VALUES (?, ?, ?)",
		userID[:],
		"ops-test-"+userID.String()+"@example.test",
		"Ops test",
	); err != nil {
		t.Fatalf("insert ops test user %s: %v", userID, err)
	}

	memberID := uuid.New()
	if _, err := env.Ops.TiDB.ExecContext(
		env.Ctx,
		"INSERT INTO tack.org_members (id, org_id, user_id) VALUES (?, ?, ?)",
		memberID[:],
		env.OrgID[:],
		userID[:],
	); err != nil {
		t.Fatalf("insert ops test member for org %s: %v", env.OrgID, err)
	}
}

func mustCreateLegacyReference(
	t *testing.T,
	env *TestEnv,
	typeKey string,
	name string,
	projectID uuid.UUID,
) *node.NodeView {
	t.Helper()
	now := clock.Now().UTC()
	props := map[string]json.RawMessage{
		"scope_id": jsonStr(projectID.String()),
		"sequence": jsonNumber(1),
	}
	current := &node.Node{
		ID:        uuid.New(),
		OrgID:     env.OrgID,
		NodeType:  typeKey,
		Name:      name,
		Props:     props,
		CreatedAt: now,
		UpdatedAt: now,
	}
	view := &node.NodeView{
		ID:        current.ID,
		OrgID:     current.OrgID,
		NodeType:  current.NodeType,
		Name:      current.Name,
		Props:     props,
		CreatedAt: current.CreatedAt,
		UpdatedAt: current.UpdatedAt,
	}
	if err := env.Stores.Nodes.CreateAtomic(
		env.Ctx,
		current,
		view,
		[]*node.Relationship{
			{
				OrgID:        env.OrgID,
				SourceID:     current.ID,
				RelationType: node.RelChildOf,
				TargetID:     projectID,
				CreatedAt:    now,
			},
		},
		[]string{"scope_id", "sequence"},
		nil,
		nil,
	); err != nil {
		t.Fatalf("create legacy %s: %v", typeKey, err)
	}

	return view
}

func hasOperation(operations []ops.Operation, name string) bool {
	for _, operation := range operations {
		if operation.Name == name {
			return true
		}
	}

	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}

	return false
}

func containsUUID(values []uuid.UUID, want uuid.UUID) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}

	return false
}

func jsonNumber(value int) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	return encoded
}
