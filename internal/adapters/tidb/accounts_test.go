package tidb

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/org"
	"goodkind.io/tack/internal/domain/user"
)

func TestTiDBAccountChangesQueueDigests(t *testing.T) {
	dsn := os.Getenv("TACK_TEST_TIDB_DSN")
	if dsn == "" {
		t.Skip("set TACK_TEST_TIDB_DSN to a disposable TiDB instance")
	}

	ctx := t.Context()
	if err := Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}

	admin, err := NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = admin.Close() })

	app := integrationRoleLogin(t, dsn, "tack_app")
	users, tokens, members := NewUserRepo(app), NewTokenRepo(app), NewOrgMemberRepo(app)
	actor := audit.Actor{Type: audit.ActorSystem, ID: uuid.New()}
	operation, err := audit.NewMutationOperation(actor, audit.SourceSystem, "tidb.account.test")
	if err != nil {
		t.Fatal(err)
	}

	mutation, err := audit.WithMutationContext(ctx, operation)
	if err != nil {
		t.Fatal(err)
	}

	userID, orgID := uuid.New(), uuid.New()
	email := userID.String() + "@example.test"
	operationID := operation.Context.OperationID
	t.Cleanup(func() { cleanAccountTest(t, admin, userID, operationID) })
	created, err := users.Create(
		mutation,
		&user.User{ID: userID, Email: email, DisplayName: "Example"},
	)
	if err != nil || created.ID != userID || created.CreatedAt.IsZero() {
		t.Fatalf("create user: %v", err)
	}

	read, err := users.GetByEmail(ctx, email)
	if err != nil || read.ID != userID {
		t.Fatalf("read user by email: %v", err)
	}

	member := &org.Member{OrgID: orgID, UserID: userID, Role: 15}
	if err := members.AddMember(mutation, member); err != nil {
		t.Fatal(err)
	}

	member.Role = 20
	if err := members.AddMember(mutation, member); err != nil {
		t.Fatal(err)
	}

	raw := uuid.NewString()
	issued, err := tokens.Create(mutation, orgID, userID, raw, "Example credential")
	if err != nil {
		t.Fatal(err)
	}

	accepted, organizations, err := tokens.ValidateWithOrgs(ctx, raw)
	if err != nil || accepted.ID != issued.ID || len(organizations) != 1 ||
		organizations[0] != orgID {
		t.Fatalf("validate token and membership: %v", err)
	}

	if err := tokens.Delete(mutation, orgID, issued.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := tokens.Validate(ctx, raw); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("validate revoked token: %v", err)
	}

	if err := members.RemoveMember(mutation, orgID, userID); err != nil {
		t.Fatal(err)
	}

	expired, err := tokens.CreateExpiring(
		mutation,
		orgID,
		userID,
		raw,
		"Expired credential",
		time.Unix(1, 0),
	)
	if err != nil {
		t.Fatal(err)
	}

	if expired.ExpiresAt == nil || expired.ExpiresAt.Location() != time.UTC {
		t.Fatal("read expiration in UTC")
	}

	if _, err := tokens.Validate(ctx, raw); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("validate expired token: %v", err)
	}

	expect := map[audit.Verb][2]int{
		audit.VerbUserCreate:       {0, 1},
		audit.VerbOrgMemberAdd:     {0, 1},
		audit.VerbOrgMemberRoleSet: {1, 1},
		audit.VerbOrgMemberRemove:  {1, 0},
		audit.VerbAuthTokenCreate:  {0, 2},
		audit.VerbAuthTokenRevoke:  {1, 0},
	}
	checkAccountAuditEvents(
		t,
		admin,
		operationID,
		[]string{email, raw, "Example credential"},
		expect,
	)
}
