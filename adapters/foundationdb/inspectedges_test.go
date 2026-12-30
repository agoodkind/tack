package foundationdb_test

import (
	"testing"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"

	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"
	"github.com/google/uuid"
)

func TestQueryNodeRecordsDeduplicatesOrganizationsAndOrdersEveryFamily(t *testing.T) {
	database := openRecordDatabase(t)
	nodeID := uuid.Must(uuid.NewV7())
	identifier := nodeID.String()
	transaction, err := database.CreateTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Cancel()

	organizations := []string{
		"00000000-0000-0000-0000-000000000002",
		"00000000-0000-0000-0000-000000000001",
	}
	for index, orgID := range organizations {
		nodeType := []string{"zeta", "alpha"}[index]
		relation := []string{"relates_to", "blocks"}[index]

		peerID := uuid.Must(uuid.NewV7()).String()
		for _, key := range []tuple.Tuple{
			{"node_instance", orgID, nodeType, identifier},
			{"node_view", orgID, nodeType, identifier},
			{"node_by_property", orgID, nodeType, "identifier", []byte("z"), identifier},
			{"node_by_property", orgID, nodeType, "identifier", []byte("a"), identifier},
			{"relationship", orgID, identifier, relation, peerID},
			{"relationship_reverse", orgID, identifier, relation, peerID},
		} {
			transaction.Set(relationListFixtureKey(key), []byte("{}"))
		}
	}

	if err := transaction.Commit().Get(); err != nil {
		t.Fatal(err)
	}

	report, err := fdbadapter.NewInspectStore(database).QueryNodeRecords(t.Context(), nodeID)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.Relationships) != 2 || len(report.RelationshipReverseRows) != 2 {
		t.Fatalf("expected one scan per organization, got %+v", report)
	}

	if report.NodeInstances[0].NodeType != "alpha" {
		t.Fatalf("NodeInstances[0].NodeType = %q want alpha", report.NodeInstances[0].NodeType)
	}

	if report.NodeViews[0].NodeType != "alpha" {
		t.Fatalf("NodeViews[0].NodeType = %q want alpha", report.NodeViews[0].NodeType)
	}

	if string(report.PropertyIndexRows[0].EncodedValue) != `a` {
		t.Fatalf(
			"PropertyIndexRows[0].EncodedValue = %s want \"a\"",
			report.PropertyIndexRows[0].EncodedValue,
		)
	}

	if report.Relationships[0].RelationType != "blocks" {
		t.Fatalf(
			"Relationships[0].RelationType = %q want blocks",
			report.Relationships[0].RelationType,
		)
	}

	if report.RelationshipReverseRows[0].RelationType != "blocks" {
		t.Fatalf(
			"RelationshipReverseRows[0].RelationType = %q want blocks",
			report.RelationshipReverseRows[0].RelationType,
		)
	}
}
