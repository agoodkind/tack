package ops

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"

	fdbadapter "goodkind.io/tack/adapters/foundationdb"
	"goodkind.io/tack/adapters/tidb"
	tidbaudit "goodkind.io/tack/adapters/tidb/audit"
	"goodkind.io/tack/adapters/tidb/tidbtest"
	"goodkind.io/tack/core/domain/org"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/core/service"
)

// actAsMemberRole is the org_members role of the seeded user.
const actAsMemberRole = 15

// actAsFixture wires the command to the dependencies the command factory
// builds: the SQL outbox, user repository, and org member repository on the
// test ledger, and the node reader and node service on the FoundationDB
// stores. The user is a member of the project's org and not of the outside
// org.
type actAsFixture struct {
	deps            actAsDeps
	pool            *sql.DB
	stores          *fdbadapter.Stores
	user            *user.User
	orgID           uuid.UUID
	parentID        uuid.UUID
	outsideParentID uuid.UUID
}

func newActAsFixture(t *testing.T, operatorFlags []string) actAsFixture {
	t.Helper()
	pool := tidbtest.Engine.TiDBPool(t, tidbtest.Engine.TiDB(t))
	stores := actAsStores(t)
	nodes, err := service.NewNodeService(
		stores.Nodes,
		stores.Views,
		stores.NodeTypes,
		stores.PropertyDefs,
		stores.Relationships,
		stores.NodeDeleter,
		tidb.NewOrgMemberRepo(pool),
		stores.Relationships,
	)
	if err != nil {
		t.Fatalf("build the node service: %v", err)
	}

	orgID := writeActAsOrg(t, stores, "act-as-member-org")
	outsideOrgID := writeActAsOrg(t, stores, "act-as-outside-org")
	workspaceID := createActAsScope(t, nodes, "workspace", "Main", orgID)
	projectID := createActAsScope(t, nodes, "project", "Board", workspaceID)
	users := tidb.NewUserRepo(pool)
	members := tidb.NewOrgMemberRepo(pool)
	member := seedActAsMember(t, pool, users, members, orgID)

	return actAsFixture{
		deps: actAsDeps{
			outbox:   tidbaudit.NewTiDBOutbox(pool),
			identity: flagOperatorSource(t, operatorFlags),
			users:    users,
			members:  members,
			reader:   stores.Views,
			nodes:    nodes,
		},
		pool:            pool,
		stores:          stores,
		user:            member,
		orgID:           orgID,
		parentID:        projectID,
		outsideParentID: outsideOrgID,
	}
}

// seedActAsMember creates a user with a unique email and adds it to orgID
// through the production repositories, and deletes the user and its
// membership when the test ends.
func seedActAsMember(
	t *testing.T,
	pool *sql.DB,
	users *tidb.UserRepo,
	members *tidb.OrgMemberRepo,
	orgID uuid.UUID,
) *user.User {
	t.Helper()
	created, err := users.Create(
		actAsFixtureContext(t),
		&user.User{
			ID:          uuid.Must(uuid.NewV7()),
			Email:       "act-as-" + uuid.NewString()[:8] + "@example.test",
			DisplayName: "Member",
			AvatarURL:   nil,
		},
	)
	if err != nil {
		t.Fatalf("create the member user: %v", err)
	}

	t.Cleanup(func() {
		_, _ = pool.ExecContext(
			context.WithoutCancel(t.Context()),
			`DELETE FROM tack.users WHERE id = ?`,
			created.ID[:],
		)
	})
	membership := &org.Member{ID: uuid.Nil, OrgID: orgID, UserID: created.ID, Role: actAsMemberRole}
	if err := members.AddMember(actAsFixtureContext(t), membership); err != nil {
		t.Fatalf("add the member to org %s: %v", orgID, err)
	}

	return created
}
