package tidb

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/user"
)

func TestTiDBUserCreationRollsBackWhenAuditQueueRejectsInsert(t *testing.T) {
	dsn := os.Getenv("TACK_TEST_TIDB_DSN")
	if dsn == "" {
		t.Skip("set TACK_TEST_TIDB_DSN to a disposable TiDB instance")
	}

	if err := Migrate(t.Context(), dsn); err != nil {
		t.Fatal(err)
	}

	repo := NewUserRepo(
		integrationLogin(
			t,
			dsn,
			func(identity string) []string {
				return []string{"GRANT SELECT, INSERT ON tack.users TO " + identity}
			},
		),
	)
	actor := audit.Actor{Type: audit.ActorSystem, ID: uuid.New()}
	operation, err := audit.NewMutationOperation(actor, audit.SourceSystem, "tidb.account.rollback")
	if err != nil {
		t.Fatal(err)
	}

	ctx, err := audit.WithMutationContext(t.Context(), operation)
	if err != nil {
		t.Fatal(err)
	}

	id := uuid.New()
	_, err = repo.Create(ctx, &user.User{ID: id, Email: id.String() + "@example.test"})
	if !accessDenied(err) {
		t.Fatalf("create user without queue permission: got %v, want access denied", err)
	}

	if _, err := repo.GetByID(ctx, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("read user after rejected queue write: got %v, want user absent", err)
	}
}
