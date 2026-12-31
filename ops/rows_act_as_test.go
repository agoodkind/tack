package ops

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/testenv/opsoutbox"
)

func actAsInput(f actAsFixture, email, reason string) actAsCreateInput {
	return actAsCreateInput{
		Email:    email,
		Reason:   reason,
		ParentID: f.parentID.String(),
		NodeType: "issue",
		Name:     "Fix the board",
	}
}

// actAsGrantRows reads the grant rows naming the fixture's user from the
// operator outbox.
func actAsGrantRows(t *testing.T, f actAsFixture) []audit.Event {
	t.Helper()
	filter := opsoutbox.Filter{
		Verb:  audit.VerbOpsActAsGrant,
		Path:  []string{"entity", "id"},
		Value: f.user.ID.String(),
	}
	deleteOutboxRowsAfterTest(t, f.pool, filter)

	return opsoutbox.Events(t, f.pool, filter)
}

// actAsCreatedNode reads the node ID from the command's report and reads the
// node back through the node reader.
func actAsCreatedNode(t *testing.T, f actAsFixture, report *bytes.Buffer) *node.View {
	t.Helper()
	var result actAsCreateResult
	if err := json.Unmarshal(report.Bytes(), &result); err != nil {
		t.Fatalf("decode the report: %v\n%s", err, report.String())
	}

	nodeID, err := uuid.Parse(result.NodeID)
	if err != nil {
		t.Fatalf("report node_id %q: %v", result.NodeID, err)
	}

	view, err := f.stores.Views.Get(t.Context(), nodeID)
	if err != nil || view == nil {
		t.Fatalf("read node %s back: view %+v, err %v", nodeID, view, err)
	}

	return view
}

// actAsUserRow returns the one node.create row for nodeID that the store
// committed to the FoundationDB outbox with the node.
func actAsUserRow(t *testing.T, f actAsFixture, nodeID uuid.UUID) audit.Event {
	t.Helper()
	var matches []audit.Event

	for _, row := range actAsOutboxRows(t, f.stores) {
		if row.Verb == string(audit.VerbNodeCreate) && row.Entity.ID == nodeID {
			matches = append(matches, row)
		}
	}

	if len(matches) != 1 {
		t.Fatalf("node.create rows for %s = %+v, want one", nodeID, matches)
	}

	return matches[0]
}

// actAsRowProvenance decodes the act_as provenance from a user row's extra.
func actAsRowProvenance(t *testing.T, row audit.Event) audit.ActProvenance {
	t.Helper()
	var extra struct {
		ActAs audit.ActProvenance `json:"act_as"`
	}
	if err := json.Unmarshal(row.Extra, &extra); err != nil {
		t.Fatalf("decode the user row's extra: %v", err)
	}

	return extra.ActAs
}

// requireNoActAsWrite fails the test if the act-as command records a grant row
// for the fixture user in the YugabyteDB operator outbox, commits a
// FoundationDB outbox row with the fixture user as the actor, or creates an
// issue in the member org. It ignores FoundationDB outbox rows that fixture
// setup commits under a system actor when creating the org, workspace, and
// project.
func requireNoActAsWrite(t *testing.T, f actAsFixture) {
	t.Helper()
	grants := actAsGrantRows(t, f)
	var userRows []audit.Event

	for _, row := range actAsOutboxRows(t, f.stores) {
		if row.Actor.ID == f.user.ID {
			userRows = append(userRows, row)
		}
	}

	issues := actAsIssues(t, f.stores, f.orgID)
	if len(grants) != 0 || len(userRows) != 0 || len(issues) != 0 {
		t.Fatalf(
			"recorded %d grant rows and %d user rows and created %d issues, want none",
			len(grants),
			len(userRows),
			len(issues),
		)
	}
}
