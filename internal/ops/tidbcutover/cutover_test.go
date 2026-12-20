package tidbcutover_test

import (
	"errors"
	"testing"

	"github.com/go-sql-driver/mysql"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/ops/tidbcutover"
)

func testCutoverConfig(rootSecret, adminAddr string) *config.Config {
	cfg := &config.Config{
		SQLBackend:                    config.SQLBackendTiDB,
		DatabaseURL:                   "tack_app:app_fixture_01@tcp(tack-tidb:4000)/tack?tls=true",
		AuditConsumerTiDBWriterDSN:    "tack_audit_writer:writer_fixture_02@tcp(tack-tidb:4000)/tack",
		AuditConsumerTiDBPublisherDSN: "tack_audit_publisher:pub_fixture_03@tcp(tack-tidb:4000)/tack",
		AuditReaderDSN:                "tack_audit_reader:reader_fixture_04@tcp(tack-tidb:4000)/tack",
		AuditRedactorDSN:              "tack_audit_redactor:redactor_fixture_05@tcp(tack-tidb:4000)/tack",
		AuditOperatorDSN:              "tack_audit_operator:operator_fixture_06@tcp(tack-tidb:4000)/tack",
		TiDBAdminAddr:                 adminAddr,
	}
	cfg.TiDBRootPassword = rootSecret

	return cfg
}

func TestAdminDSN(t *testing.T) {
	t.Parallel()

	withoutRoot := testCutoverConfig("", "tack-tidb-restore:4000")
	dsn, err := tidbcutover.AdminDSN(withoutRoot)
	if err != nil || dsn != withoutRoot.DatabaseURL {
		t.Fatalf("empty root secret = (%q, %v), want original DatabaseURL", dsn, err)
	}

	withRoot := testCutoverConfig("root_fixture_99", "")
	dsn, err = tidbcutover.AdminDSN(withRoot)
	if err != nil {
		t.Fatalf("with root secret: %v", err)
	}

	parsed, err := mysql.ParseDSN(dsn)
	if err != nil || parsed.User != "root" || parsed.Passwd != "root_fixture_99" ||
		parsed.Addr != "tack-tidb:4000" {
		t.Fatalf("parsed default admin DSN = %+v, %v", parsed, err)
	}

	withOverride := testCutoverConfig("root_fixture_99", "tack-tidb-restore:4000")
	dsn, err = tidbcutover.AdminDSN(withOverride)
	if err != nil {
		t.Fatalf("with override addr: %v", err)
	}

	parsed, err = mysql.ParseDSN(dsn)
	if err != nil || parsed.User != "root" || parsed.Addr != "tack-tidb-restore:4000" {
		t.Fatalf("parsed overridden admin DSN = %+v, %v", parsed, err)
	}
}

func TestPrimaryAdminDSN(t *testing.T) {
	t.Parallel()

	cfg := testCutoverConfig("root_fixture_99", "tack-tidb-restore:4000")
	dsn, err := tidbcutover.PrimaryAdminDSN(cfg)
	if err != nil {
		t.Fatalf("primary admin DSN: %v", err)
	}

	parsed, err := mysql.ParseDSN(dsn)
	if err != nil || parsed.User != "root" || parsed.Passwd != "root_fixture_99" ||
		parsed.Addr != "tack-tidb:4000" {
		t.Fatalf("parsed primary admin DSN = %+v, %v", parsed, err)
	}
}

func TestServiceLogins(t *testing.T) {
	t.Parallel()

	cfg := testCutoverConfig("root_fixture_99", "")
	cfg.AuditConsumerTiDBWriterDSN = ""
	cfg.AuditWriterDSN = "tack_audit_writer:fallback_writer_02@tcp(tack-tidb:4000)/tack"

	logins, err := tidbcutover.ServiceLogins(cfg, "tack-tidb-restore:4000")
	if err != nil {
		t.Fatalf("ServiceLogins: %v", err)
	}

	if len(logins) != 6 {
		t.Fatalf("len(logins) = %d, want 6", len(logins))
	}

	parsedWriter, err := mysql.ParseDSN(logins[1].DSN)
	if err != nil || logins[1].Role != "tack_audit_writer" ||
		parsedWriter.Passwd != "fallback_writer_02" {
		t.Fatalf("writer fallback login = %+v (%v)", logins[1], err)
	}

	for _, login := range logins {
		parsed, parseErr := mysql.ParseDSN(login.DSN)
		if parseErr != nil || parsed.Addr != "tack-tidb-restore:4000" {
			t.Fatalf(
				"login %s addr = %q (%v), want tack-tidb-restore:4000",
				login.Role,
				parsed.Addr,
				parseErr,
			)
		}
	}
}

func TestServiceLoginsValidation(t *testing.T) {
	t.Parallel()

	badUser := testCutoverConfig("", "")
	badUser.DatabaseURL = "Bad-User:app_fixture_01@tcp(tack-tidb:4000)/tack"
	if _, err := tidbcutover.ServiceLogins(badUser, ""); !errors.Is(
		err,
		tidbcutover.ErrUsernameInvalid,
	) {
		t.Fatalf("bad username err = %v, want ErrUsernameInvalid", err)
	}

	emptySecret := testCutoverConfig("", "")
	emptySecret.AuditReaderDSN = "tack_audit_reader@tcp(tack-tidb:4000)/tack"
	if _, err := tidbcutover.ServiceLogins(emptySecret, ""); !errors.Is(
		err,
		tidbcutover.ErrCredentialMissing,
	) {
		t.Fatalf("empty credential err = %v, want ErrCredentialMissing", err)
	}

	badSecret := testCutoverConfig("", "")
	badSecret.AuditOperatorDSN = "tack_audit_operator:bad'quote@tcp(tack-tidb:4000)/tack"
	if _, err := tidbcutover.ServiceLogins(badSecret, ""); !errors.Is(
		err,
		tidbcutover.ErrCredentialInvalid,
	) {
		t.Fatalf("invalid credential err = %v, want ErrCredentialInvalid", err)
	}
}

func TestRunRejectsInvalidStageAndRestoreTarget(t *testing.T) {
	t.Parallel()

	cfg := testCutoverConfig("root_fixture_99", "")
	if _, err := tidbcutover.Run(t.Context(), cfg, "bogus", true); !errors.Is(
		err,
		tidbcutover.ErrInvalidStage,
	) {
		t.Fatalf("invalid stage err = %v, want ErrInvalidStage", err)
	}

	sameAddr := testCutoverConfig("root_fixture_99", "tack-tidb:4000")
	if _, err := tidbcutover.Run(
		t.Context(),
		sameAddr,
		tidbcutover.StageVerifyRestore,
		true,
	); !errors.Is(err, tidbcutover.ErrRestoreAddr) {
		t.Fatalf("same restore addr err = %v, want ErrRestoreAddr", err)
	}
}
