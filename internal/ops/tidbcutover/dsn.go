// Package tidbcutover implements TiDB cutover preparation, login
// provisioning, isolation checks, and point-in-time restore verification.
package tidbcutover

import (
	"errors"
	"fmt"
	"log/slog"
	"regexp"

	"github.com/go-sql-driver/mysql"
	"goodkind.io/tack/internal/config"
)

const tiDBRootUser = "root"

var (
	// ErrServiceDSNMissing reports a missing TiDB service connection string.
	ErrServiceDSNMissing = errors.New("TiDB service DSN is empty")
	// ErrUsernameInvalid reports a login username outside ^[a-z0-9_]+$.
	ErrUsernameInvalid = errors.New("TiDB login username contains invalid characters")
	// ErrCredentialMissing reports a service DSN without a credential.
	ErrCredentialMissing = errors.New("TiDB login credential is empty")
	// ErrCredentialInvalid reports a credential outside ^[A-Za-z0-9_-]+$.
	ErrCredentialInvalid = errors.New("TiDB login credential contains invalid characters")

	tiDBUsernamePattern   = regexp.MustCompile("^[a-z0-9_]+$")
	tiDBCredentialPattern = regexp.MustCompile("^[A-Za-z0-9_-]+$")
)

// LoginSpec describes one parsed TiDB service login and its target role.
type LoginSpec struct {
	// Role names the TiDB role granted to Username.
	Role string
	// Username is the validated SQL login account name.
	Username string
	// DSN is the formatted MySQL connection string for this login.
	DSN string

	credential string
}

type loginSource struct {
	envVar string
	role   string
	rawDSN string
}

func newLoginSpec(role, username, credential, dsn string) LoginSpec {
	return LoginSpec{Role: role, Username: username, DSN: dsn, credential: credential}
}

// AdminDSN builds the administrative TiDB connection string for cutover runs.
//
// It replaces the user and credential with root when TACK_TIDB_ROOT_PASSWORD
// is set, and overrides the host address when TACK_TIDB_ADMIN_ADDR is set.
//
//   - Empty TACK_TIDB_ROOT_PASSWORD returns cfg.DatabaseURL unchanged.
//   - Set TACK_TIDB_ROOT_PASSWORD and TACK_TIDB_ADMIN_ADDR rewrites both.
//   - Malformed cfg.DatabaseURL returns an error.
func AdminDSN(cfg *config.Config) (string, error) {
	return buildAdminDSN(cfg.DatabaseURL, cfg.TiDBRootPassword, cfg.TiDBAdminAddr)
}

// PrimaryAdminDSN builds the administrative TiDB connection string for the
// primary cluster address in cfg.DatabaseURL.
//
// It ignores cfg.TiDBAdminAddr so restore verification can drop temporary
// drill databases on the primary cluster after checking a restored cluster.
//
//   - Empty TACK_TIDB_ROOT_PASSWORD returns cfg.DatabaseURL unchanged.
//   - Set TACK_TIDB_ROOT_PASSWORD keeps cfg.DatabaseURL host address.
//   - Malformed cfg.DatabaseURL returns an error.
func PrimaryAdminDSN(cfg *config.Config) (string, error) {
	return buildAdminDSN(cfg.DatabaseURL, cfg.TiDBRootPassword, "")
}

func buildAdminDSN(databaseURL, rootSecret, overrideAddr string) (string, error) {
	if rootSecret == "" {
		return databaseURL, nil
	}

	parsed, err := mysql.ParseDSN(databaseURL)
	if err != nil {
		slog.Error("tidb.cutover.admin_dsn_parse_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("parse TiDB database DSN: %w", err)
	}

	parsed.User = tiDBRootUser
	parsed.Passwd = rootSecret
	if overrideAddr != "" {
		parsed.Addr = overrideAddr
	}

	return parsed.FormatDSN(), nil
}

func parseDSNAddr(rawDSN string) (string, error) {
	parsed, err := mysql.ParseDSN(rawDSN)
	if err != nil {
		slog.Error("tidb.cutover.addr_parse_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("parse TiDB DSN address: %w", err)
	}

	return parsed.Addr, nil
}

// ServiceLogins parses and validates the six TiDB service login DSNs.
//
// It maps each service DSN to its TiDB role and rewrites every host address
// when overrideAddr is non-empty for restore cluster verification.
//
//   - Empty AUDIT_CONSUMER_TIDB_WRITER_DSN falls back to AUDIT_WRITER_DSN.
//   - Invalid usernames or credentials fail with a typed error.
//   - Non-empty overrideAddr rewrites Addr on every returned LoginSpec.DSN.
func ServiceLogins(cfg *config.Config, overrideAddr string) ([]LoginSpec, error) {
	writerDSN := firstNonEmpty(cfg.AuditConsumerTiDBWriterDSN, cfg.AuditWriterDSN)
	sources := []loginSource{
		{envVar: "DATABASE_URL", role: "tack_app", rawDSN: cfg.DatabaseURL},
		{envVar: "AUDIT_CONSUMER_TIDB_WRITER_DSN", role: "tack_audit_writer", rawDSN: writerDSN},
		{
			envVar: "AUDIT_CONSUMER_TIDB_PUBLISHER_DSN",
			role:   "tack_audit_publisher",
			rawDSN: cfg.AuditConsumerTiDBPublisherDSN,
		},
		{envVar: "AUDIT_READER_DSN", role: "tack_audit_reader", rawDSN: cfg.AuditReaderDSN},
		{envVar: "AUDIT_REDACTOR_DSN", role: "tack_audit_redactor", rawDSN: cfg.AuditRedactorDSN},
		{envVar: "AUDIT_OPERATOR_DSN", role: "tack_audit_operator", rawDSN: cfg.AuditOperatorDSN},
	}

	logins := make([]LoginSpec, 0, len(sources))
	for _, source := range sources {
		spec, err := parseLoginSpec(source, overrideAddr)
		if err != nil {
			return nil, err
		}

		logins = append(logins, spec)
	}

	return logins, nil
}

func parseLoginSpec(source loginSource, overrideAddr string) (LoginSpec, error) {
	if source.rawDSN == "" {
		return logLoginSpecError(source, ErrServiceDSNMissing)
	}

	parsed, err := mysql.ParseDSN(source.rawDSN)
	if err != nil {
		return logLoginSpecError(source, err)
	}

	if !tiDBUsernamePattern.MatchString(parsed.User) {
		return logLoginSpecError(source, ErrUsernameInvalid)
	}

	if parsed.Passwd == "" {
		return logLoginSpecError(source, ErrCredentialMissing)
	}

	if !tiDBCredentialPattern.MatchString(parsed.Passwd) {
		return logLoginSpecError(source, ErrCredentialInvalid)
	}

	if overrideAddr != "" {
		parsed.Addr = overrideAddr
	}

	return newLoginSpec(source.role, parsed.User, parsed.Passwd, parsed.FormatDSN()), nil
}

func logLoginSpecError(source loginSource, err error) (LoginSpec, error) {
	slog.Error(
		"tidb.cutover.login_spec_invalid",
		slog.String("env_var", source.envVar),
		slog.String("role", source.role),
		slog.String("err", err.Error()),
	)

	return LoginSpec{}, fmt.Errorf("%s (%s): %w", source.envVar, source.role, err)
}

func firstNonEmpty(primary, fallback string) string {
	if primary != "" {
		return primary
	}

	return fallback
}
