package tidbcutover

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
)

const (
	appRoleName         = "tack_app"
	auditReaderRoleName = "tack_audit_reader"
)

var errRequiredRoleMissing = errors.New("required TiDB service role is missing")

// provisionLogins creates or rotates each TiDB service login and sets its
// default role through the administrative connection pool.
func provisionLogins(ctx context.Context, adminPool *sql.DB, logins []LoginSpec) error {
	for _, login := range logins {
		identity := fmt.Sprintf("'%s'@'%%'", login.Username)
		statements := []string{
			fmt.Sprintf(
				"CREATE USER IF NOT EXISTS %s IDENTIFIED BY '%s'",
				identity,
				login.credential,
			),
			fmt.Sprintf("ALTER USER %s IDENTIFIED BY '%s'", identity, login.credential),
			fmt.Sprintf("GRANT '%s' TO %s", login.Role, identity),
			fmt.Sprintf("SET DEFAULT ROLE '%s' TO %s", login.Role, identity),
		}

		for index, statement := range statements {
			if _, err := adminPool.ExecContext(ctx, statement); err != nil {
				slog.ErrorContext(
					ctx,
					"tidb.cutover.login_provision_failed",
					slog.String("user", login.Username),
					slog.String("role", login.Role),
					slog.Int("step", index+1),
					slog.String("err", err.Error()),
				)

				return fmt.Errorf(
					"provision TiDB login %s (%s) step %d: %w",
					login.Username,
					login.Role,
					index+1,
					err,
				)
			}
		}
	}

	slog.InfoContext(ctx, "tidb.cutover.logins_provisioned", slog.Int("login_count", len(logins)))

	return nil
}

// verifyLoginsAndIsolation pings every TiDB service login on a fresh
// connection and checks least-privilege isolation for app and reader roles.
func verifyLoginsAndIsolation(
	ctx context.Context,
	adminPool *sql.DB,
	logins []LoginSpec,
) error {
	for _, login := range logins {
		if err := tidb.PingFreshConnection(ctx, login.DSN); err != nil {
			slog.ErrorContext(
				ctx,
				"tidb.cutover.login_ping_failed",
				slog.String("user", login.Username),
				slog.String("role", login.Role),
				slog.String("err", err.Error()),
			)

			return fmt.Errorf("ping TiDB login %s (%s): %w", login.Username, login.Role, err)
		}
	}

	appLogin, err := findLoginByRole(ctx, logins, appRoleName)
	if err != nil {
		return err
	}

	readerLogin, err := findLoginByRole(ctx, logins, auditReaderRoleName)
	if err != nil {
		return err
	}

	if err := verifyLeastPrivilege(ctx, adminPool, appLogin, readerLogin); err != nil {
		return err
	}

	slog.InfoContext(ctx, "tidb.cutover.isolation_verified", slog.Int("login_count", len(logins)))

	return nil
}

func findLoginByRole(ctx context.Context, logins []LoginSpec, role string) (LoginSpec, error) {
	for _, login := range logins {
		if login.Role == role {
			return login, nil
		}
	}

	slog.ErrorContext(
		ctx,
		"tidb.cutover.role_missing",
		slog.String("role", role),
		slog.String("err", errRequiredRoleMissing.Error()),
	)

	return LoginSpec{}, fmt.Errorf("%w: %s", errRequiredRoleMissing, role)
}
