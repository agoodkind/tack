package ops

import (
	"database/sql/driver"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/config"
)

func TestNewEnvSelectsTiDBBackend(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	_, unsupportedErr := NewEnv(
		ctx,
		&config.Config{SQLBackend: "sqlite", DatabaseURL: "file::memory:"},
	)
	if !errors.Is(unsupportedErr, errUnsupportedOpsSQLBackend) {
		t.Fatalf(
			"unsupported backend err = %v, want %v",
			unsupportedErr,
			errUnsupportedOpsSQLBackend,
		)
	}

	_, emptyErr := NewEnv(
		ctx,
		&config.Config{SQLBackend: config.SQLBackendTiDB, DatabaseURL: ""},
	)
	if emptyErr == nil || !strings.Contains(emptyErr.Error(), "tidb:") {
		t.Fatalf("empty TiDB DSN err = %v, want tidb prefix", emptyErr)
	}

	_, badDSNErr := NewEnv(
		ctx,
		&config.Config{
			SQLBackend:  config.SQLBackendTiDB,
			DatabaseURL: "postgres://user:pass@localhost:5432/tack",
		},
	)
	if badDSNErr == nil || !strings.Contains(badDSNErr.Error(), "tidb:") {
		t.Fatalf("non-MySQL DSN on TiDB backend err = %v, want tidb prefix", badDSNErr)
	}
}

func TestEnvTiDBHelpersAndClose(t *testing.T) {
	t.Parallel()

	firstOrg := uuid.Must(uuid.NewV7())
	secondOrg := uuid.Must(uuid.NewV7())
	var capturedQuery string

	database := openStubSQLDB(&stubSQLDriver{
		onQuery: func(query string) (*stubSQLRows, error) {
			capturedQuery = query

			return &stubSQLRows{
				columns: []string{"org_id"},
				rows: [][]driver.Value{
					{firstOrg[:]},
					{secondOrg[:]},
				},
				index: 0,
			}, nil
		},
		requireReadOnly: false,
	})

	env := &Env{
		Cfg:    &config.Config{SQLBackend: config.SQLBackendTiDB},
		Pool:   nil,
		TiDB:   database,
		Stores: nil,
		Log:    slog.Default(),
	}

	repos := env.sqlRepos()
	if _, ok := repos.members.(*tidb.OrgMemberRepo); !ok {
		t.Fatalf("sqlRepos().members = %T, want *tidb.OrgMemberRepo", repos.members)
	}

	if _, ok := repos.users.(*tidb.UserRepo); !ok {
		t.Fatalf("sqlRepos().users = %T, want *tidb.UserRepo", repos.users)
	}

	orgIDs, err := listOrgIDs(t.Context(), env)
	if err != nil {
		t.Fatalf("listOrgIDs: %v", err)
	}

	if capturedQuery != "SELECT DISTINCT org_id FROM tack.org_members" {
		t.Fatalf("query = %q, want tack.org_members query", capturedQuery)
	}

	if len(orgIDs) != 2 {
		t.Fatalf("len(orgIDs) = %d, want 2", len(orgIDs))
	}

	if _, ok := orgIDs[firstOrg]; !ok {
		t.Fatalf("orgIDs missing %s", firstOrg)
	}

	if _, ok := orgIDs[secondOrg]; !ok {
		t.Fatalf("orgIDs missing %s", secondOrg)
	}

	env.Close()
	if err := database.PingContext(t.Context()); err == nil {
		t.Fatal("TiDB pool remained open after Env.Close()")
	}
}

func TestAuditConsumerOffsetsTiDBPaths(t *testing.T) {
	t.Parallel()

	factory := &cli.Factory{
		Cfg: &config.Config{
			SQLBackend:            config.SQLBackendTiDB,
			DatabaseURL:           "",
			AuditReaderDSN:        "postgres://invalid-for-mysql@localhost/tack",
			AuditKafkaBrokers:     "127.0.0.1:9092",
			AuditKafkaTopic:       "audit.events.v1",
			FDBClusterFile:        filepath.Join(t.TempDir(), "missing.cluster"),
			FDBTransactionTimeout: time.Second,
		},
		In:  nil,
		Out: nil,
		Err: nil,
	}

	_, err := readAuditConsumerOffsets(t.Context(), factory)
	if err == nil || !strings.Contains(err.Error(), "open TiDB reader pool") {
		t.Fatalf("readAuditConsumerOffsets err = %v, want TiDB reader pool failure", err)
	}

	_, outboxErr := countFoundationDBOutbox(t.Context(), factory)
	if outboxErr == nil || !strings.Contains(outboxErr.Error(), "FoundationDB") {
		t.Fatalf("countFoundationDBOutbox err = %v, want FoundationDB error", outboxErr)
	}

	if strings.Contains(outboxErr.Error(), "postgres") ||
		strings.Contains(outboxErr.Error(), "tidb") {
		t.Fatalf("countFoundationDBOutbox unexpectedly opened SQL: %v", outboxErr)
	}
}
