package tidb

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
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

	app := integrationUser(t, dsn)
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
	created, err := users.Create(mutation, &user.User{ID: userID, Email: email, DisplayName: "Example"})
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
	if err != nil || accepted.ID != issued.ID || len(organizations) != 1 || organizations[0] != orgID {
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
	expired, err := tokens.CreateExpiring(mutation, orgID, userID, raw, "Expired credential", time.Unix(1, 0))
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
	checkAccountAuditEvents(t, admin, operationID, []string{email, raw, "Example credential"}, expect)
}

const accountTestOperation = "JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.context.operation_id')) = ?"

func checkAccountAuditEvents(
	t *testing.T,
	admin *sql.DB,
	operationID uuid.UUID,
	sensitive []string,
	want map[audit.Verb][2]int,
) {
	t.Helper()
	rows, err := admin.QueryContext(
		t.Context(), "SELECT event FROM audit.pending_events WHERE "+accountTestOperation, operationID.String(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	seen := make(map[audit.Verb][2]int, len(want))
	for rows.Next() {
		var raw []byte
		var event audit.Event
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &event); err != nil {
			t.Fatal(err)
		}

		for _, value := range sensitive {
			if bytes.Contains(raw, []byte(value)) {
				t.Errorf("queued audit event %s includes account data", event.EventID)
			}
		}
		if event.Delta == nil {
			t.Fatalf("queued audit event %s has no change", event.EventID)
		}
		verb := audit.Verb(event.Verb)
		count := seen[verb]
		if event.Delta.BeforeSHA256 != "" {
			count[0]++
		}
		if event.Delta.AfterSHA256 != "" {
			count[1]++
		}
		seen[verb] = count
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for verb, expected := range want {
		if got := seen[verb]; got != expected {
			t.Errorf("audit hash counts for %s = %v, want %v", verb, got, expected)
		}
	}
}

func cleanAccountTest(t *testing.T, admin *sql.DB, userID, operationID uuid.UUID) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	if _, err := admin.ExecContext(
		ctx, "DELETE FROM audit.pending_events WHERE "+accountTestOperation, operationID.String(),
	); err != nil {
		t.Error(err)
	}
	if _, err := admin.ExecContext(ctx, "DELETE FROM tack.users WHERE id = ?", userID[:]); err != nil {
		t.Error(err)
	}
}
