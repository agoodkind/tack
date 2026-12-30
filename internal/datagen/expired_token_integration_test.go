package datagen

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/domain/user"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/adapters/tidb/tidbtest"
)

// TestExpireTokenRunsAsTheAppLogin pins the QA failure of 2026-09-18: after
// the application role lost UPDATE on api_tokens, the generator's
// expired-token step failed with permission denied and every soak stopped at
// bootstrap. The step now runs as a login holding only tack_app, stores a
// token already past its expiry, and the real validator refuses it.
func TestExpireTokenRunsAsTheAppLogin(t *testing.T) {
	dsn := tidbtest.Engine.TiDB(t)
	ctx := t.Context()
	admin := tidbtest.Engine.TiDBPool(t, dsn)
	app := tidbtest.Engine.TiDBPool(t, appLoginDSN(ctx, t, admin, dsn))

	ctx = withTestMutation(t, ctx)
	holder, err := tidb.NewUserRepo(app).Create(
		ctx,
		&user.User{
			ID:          uuid.Must(uuid.NewV7()),
			Email:       "expired-" + uuid.NewString()[:8] + "@example.test",
			DisplayName: "expired token holder",
			AvatarURL:   nil,
		},
	)
	if err != nil {
		t.Fatalf("create the holder as the app login: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.WithoutCancel(ctx)
		_, _ = admin.ExecContext(
			cleanupCtx,
			`DELETE FROM tack.api_tokens WHERE user_id = ?`,
			holder.ID[:],
		)
		_, _ = admin.ExecContext(cleanupCtx, `DELETE FROM tack.users WHERE id = ?`, holder.ID[:])
	})

	raw, err := tokenFor()
	if err != nil {
		t.Fatalf("generate a token: %v", err)
	}
	actor := Actor{
		UserID:       holder.ID,
		Email:        holder.Email,
		DisplayName:  "",
		Token:        "",
		RawToken:     "",
		RequestToken: "",
	}
	workspace := WorkspaceIdentity{
		OrgID:   uuid.Must(uuid.NewV7()),
		OrgSlug: "",
		Slug:    "",
		Name:    "",
		Actors:  []Actor{actor},
	}
	if err := expireToken(ctx, tidb.NewTokenRepo(app), raw, workspace); err != nil {
		t.Fatalf("expireToken as the app login: %v", err)
	}

	if _, err := tidb.NewTokenRepo(app).Validate(
		ctx,
		raw,
	); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("Validate(expired) err = %v, want unauthenticated", err)
	}
	stored, err := tidb.NewTokenRepo(app).List(ctx, holder.ID)
	if err != nil || len(stored) != 1 {
		t.Fatalf("list the holder's tokens: %d, %v", len(stored), err)
	}
	if stored[0].ExpiresAt == nil || !stored[0].ExpiresAt.Before(clock.Now()) {
		t.Fatalf("expires_at = %v, want a time in the past", stored[0].ExpiresAt)
	}
}

// withTestMutation creates a mutation operation for a service actor, attaches
// it to ctx, and returns the resulting context.
func withTestMutation(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	operation, err := audit.NewMutationOperation(
		audit.Actor{
			Type:          audit.ActorService,
			ID:            uuid.Must(uuid.NewV7()),
			Email:         "",
			Name:          "datagen test",
			SessionID:     "",
			IP:            "",
			UserAgent:     "",
			RequestID:     "",
			APITokenLabel: "",
		},
		audit.SourceSystem,
		"datagen-test",
	)
	if err != nil {
		t.Fatalf("audit.NewMutationOperation error = %v, want nil", err)
	}
	attached, err := audit.WithMutationContext(ctx, operation)
	if err != nil {
		t.Fatalf("audit.WithMutationContext error = %v, want nil", err)
	}
	return attached
}

// appLoginDSN creates a throwaway TiDB login that inherits tack_app and nothing
// else and returns the DSN rewritten to connect as it.
func appLoginDSN(ctx context.Context, t *testing.T, admin *sql.DB, adminDSN string) string {
	t.Helper()
	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatalf("login suffix: %v", err)
	}
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		t.Fatalf("login secret: %v", err)
	}
	login := "tack_test_datagen_" + hex.EncodeToString(suffix)
	encodedSecret := hex.EncodeToString(secret)
	identity := fmt.Sprintf("'%s'@'%%'", login)
	if _, err := admin.ExecContext(
		ctx,
		fmt.Sprintf("CREATE USER %s IDENTIFIED BY '%s'", identity, encodedSecret),
	); err != nil {
		t.Fatalf("create %s: %v", login, err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.WithoutCancel(ctx), "DROP USER IF EXISTS "+identity)
	})
	for _, query := range []string{
		"GRANT 'tack_app' TO " + identity,
		"SET DEFAULT ROLE 'tack_app' TO " + identity,
	} {
		if _, err := admin.ExecContext(ctx, query); err != nil {
			t.Fatalf("grant tack_app to %s: %v", login, err)
		}
	}
	parsed, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse the test DSN: %v", err)
	}
	parsed.User, parsed.Passwd = login, encodedSecret
	return parsed.FormatDSN()
}
