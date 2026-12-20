package ops

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/accounts"
	"goodkind.io/tack/internal/adapters/tidb"
	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/domain"
	"goodkind.io/tack/internal/domain/user"
)

func TestTiDBAuthTokenIssueAndRevoke(t *testing.T) {
	dsn := os.Getenv("TACK_TEST_TIDB_DSN")
	if dsn == "" {
		t.Skip("set TACK_TEST_TIDB_DSN to a disposable TiDB instance")
	}

	ctx := t.Context()
	if err := tidbmigration.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{SQLBackend: config.SQLBackendTiDB, DatabaseURL: dsn}
	repositories, err := accounts.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(repositories.Close)

	admin, err := tidb.NewPool(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = admin.Close() })

	actor := audit.Actor{Type: audit.ActorSystem, ID: uuid.New()}
	operation, err := audit.NewMutationOperation(actor, audit.SourceSystem, "tidb.auth.token.test")
	if err != nil {
		t.Fatal(err)
	}

	mutation, err := audit.WithMutationContext(ctx, operation)
	if err != nil {
		t.Fatal(err)
	}

	userID := uuid.New()
	operationID := operation.Context.OperationID.String()
	t.Cleanup(func() {
		cleanup := context.WithoutCancel(ctx)
		const deleteEvents = `
			DELETE FROM audit.pending_events
			WHERE JSON_UNQUOTE(JSON_EXTRACT(CONVERT(event USING utf8mb4), '$.context.operation_id')) = ?`
		if _, err := admin.ExecContext(cleanup, deleteEvents, operationID); err != nil {
			t.Error(err)
		}

		if _, err := admin.ExecContext(
			cleanup,
			"DELETE FROM tack.users WHERE id = ?",
			userID[:],
		); err != nil {
			t.Error(err)
		}
	})

	email := userID.String() + "@example.test"
	if _, err := repositories.Users.Create(
		mutation,
		&user.User{ID: userID, Email: email},
	); err != nil {
		t.Fatal(err)
	}

	issued, err := IssueAuthToken(mutation, repositories, email, "CLI integration")
	if err != nil {
		t.Fatal(err)
	}

	list, err := repositories.Tokens.List(ctx, userID)
	if err != nil || len(list) != 1 || list[0].ID != issued.Token.ID {
		t.Fatalf("list issued token: %v", err)
	}

	revoked, err := RevokeAuthToken(mutation, repositories, issued.Token.ID)
	if err != nil || revoked.Holder.ID != userID {
		t.Fatalf("revoke issued token: %v", err)
	}

	if _, err := repositories.Tokens.GetByID(ctx, issued.Token.ID); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("read revoked token: %v", err)
	}
}
