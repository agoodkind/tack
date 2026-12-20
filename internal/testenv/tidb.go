package testenv

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
)

const (
	// tidbService identifies the stack service that specifies the TiDB image.
	tidbService = "tidb"
	// tidbPort is the server's MySQL protocol port.
	tidbPort = "4000"
	// tidbAdminUser identifies the initial administrative login at startup.
	tidbAdminUser = "root"
	// tidbDatabase specifies the Tack account database in the returned DSN.
	tidbDatabase = "tack"
	// tidbProbeTimeout bounds one readiness probe.
	tidbProbeTimeout = 10 * time.Second
)

var (
	errTiDBConnect = errors.New("connect to TiDB")
	errTiDBQuery   = errors.New("query TiDB")
)

// tidbCommand starts a single-node in-memory unistore TiDB engine for tests.
var tidbCommand = []string{
	"--store=unistore",
	"--path=",
}

var tidbState provisioned

// TiDB returns the connection string for this process's migrated TiDB engine.
//
// The first call in a process starts one TiDB container from docker-compose.yml
// and applies every embedded TiDB migration. Later calls in the same process
// return the same root connection string so tests can create isolated logins.
//
//   - Under `go test -short`, TiDB skips the calling test.
//   - When Docker is reachable, TiDB returns a MySQL DSN such as
//     `root@tcp(172.18.0.2:4000)/tack?tls=false`.
func TiDB(t T) string {
	t.Helper()
	skipWhenShort(t)

	return tidbState.get(t, provisionTiDB)
}

// TiDBPool opens a TiDB connection pool at dsn and closes it on test cleanup.
//
// It requires a [testing.TB] because [T] does not provide Cleanup registration.
//
//   - A reachable DSN returns an open `*sql.DB` pool that closes after a test.
//   - An unreachable or invalid DSN fails the test immediately.
func TiDBPool(tb testing.TB, dsn string) *sql.DB {
	tb.Helper()
	pool, err := tidbmigration.NewPool(tb.Context(), dsn)
	if err != nil {
		tb.Fatalf("open the TiDB pool: %v", err)
	}

	tb.Cleanup(func() { _ = pool.Close() })

	return pool
}

// provisionTiDB starts this process's TiDB engine, migrates it, and returns
// its MySQL connection string.
func provisionTiDB(ctx context.Context) (string, error) {
	image, err := serviceImage(ctx, tidbService)
	if err != nil {
		return "", err
	}

	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	started, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:          tidbService,
			image:         image,
			platform:      nil,
			cmd:           tidbCommand,
			env:           nil,
			files:         nil,
			entrypoint:    nil,
			networkOf:     "",
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
			tmpfs:         nil,
		},
	)
	if err != nil {
		return "", err
	}

	dsnConfig := mysql.NewConfig()
	dsnConfig.User = tidbAdminUser
	dsnConfig.Net = "tcp"
	dsnConfig.Addr = net.JoinHostPort(started.address, tidbPort)
	dsnConfig.DBName = tidbDatabase
	dsnConfig.TLSConfig = "false"
	dsn := dsnConfig.FormatDSN()
	if err := waitForTiDB(ctx, dsn); err != nil {
		return "", err
	}

	if err := migrateTiDB(ctx, dsn); err != nil {
		return "", err
	}

	slog.InfoContext(ctx, "testenv.tidb.ready", slog.String("container", started.name))

	return dsn, nil
}

// StartEmptyTiDB starts an unmigrated TiDB engine for one test and removes it
// when the test finishes.
//
// Each call launches a fresh unistore TiDB container from docker-compose.yml
// without applying embedded migrations so migration and seed tests start from
// an empty server.
//
//   - Under `go test -short`, StartEmptyTiDB skips the calling test.
//   - When Docker is reachable, it returns a MySQL root DSN without applying
//     any migrations.
func StartEmptyTiDB(t *testing.T) string {
	t.Helper()
	skipWhenShort(t)

	ctx, cancel := context.WithTimeout(t.Context(), provisionTimeout)
	defer cancel()

	image, err := serviceImage(ctx, tidbService)
	if err != nil {
		t.Fatalf("start empty TiDB: %v", err)
	}

	cli, err := dockerClient(ctx)
	if err != nil {
		t.Fatalf("start empty TiDB: %v", err)
	}

	defer func() { _ = cli.Close() }()

	started, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:          tidbService,
			image:         image,
			platform:      nil,
			cmd:           tidbCommand,
			env:           nil,
			files:         nil,
			entrypoint:    nil,
			networkOf:     "",
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
			tmpfs:         nil,
		},
	)
	if err != nil {
		t.Fatalf("start empty TiDB: %v", err)
	}

	removeTiDBAfterTest(t, started.name)

	dsnConfig := mysql.NewConfig()
	dsnConfig.User = tidbAdminUser
	dsnConfig.Net = "tcp"
	dsnConfig.Addr = net.JoinHostPort(started.address, tidbPort)
	dsnConfig.DBName = tidbDatabase
	dsnConfig.TLSConfig = "false"
	dsn := dsnConfig.FormatDSN()
	if err := waitForTiDB(ctx, dsn); err != nil {
		t.Fatalf("start empty TiDB: %v", err)
	}

	slog.InfoContext(ctx, "testenv.tidb.empty_ready", slog.String("container", started.name))

	return dsn
}

// waitForTiDB polls until the engine answers a query as root, or fails when
// ctx ends with the last probe's error.
func waitForTiDB(ctx context.Context, dsn string) error {
	for {
		lastErr := probeTiDB(ctx, dsn)
		if lastErr == nil {
			return nil
		}

		if !sleepOrDone(ctx) {
			slog.ErrorContext(ctx, "testenv.tidb.not_ready", slog.String("err", lastErr.Error()))

			return fmt.Errorf(
				"the test TiDB engine did not answer before the deadline: %w",
				lastErr,
			)
		}
	}
}

// probeTiDB attempts a connection and query within a timeout. Startup failures
// produce debug logs and return error text for the final deadline error.
func probeTiDB(ctx context.Context, dsn string) error {
	probeCtx, cancel := context.WithTimeout(ctx, tidbProbeTimeout)
	defer cancel()
	pool, err := tidbmigration.NewPool(probeCtx, dsn)
	if err != nil {
		slog.WarnContext(ctx, "testenv.tidb.probe", slog.String("err", err.Error()))

		return fmt.Errorf("%w: %w", errTiDBConnect, err)
	}

	defer func() { _ = pool.Close() }()
	var answer int
	if err := pool.QueryRowContext(probeCtx, "SELECT 1").Scan(&answer); err != nil {
		slog.WarnContext(ctx, "testenv.tidb.probe", slog.String("err", err.Error()))

		return fmt.Errorf("%w: %w", errTiDBQuery, err)
	}

	return nil
}

// migrateTiDB applies every embedded TiDB schema migration.
func migrateTiDB(ctx context.Context, dsn string) error {
	if err := tidbmigration.Migrate(ctx, dsn); err != nil {
		slog.ErrorContext(ctx, "testenv.tidb.migrate_failed", slog.String("err", err.Error()))

		return fmt.Errorf("migrate the test TiDB engine: %w", err)
	}

	return nil
}

// removeTiDBAfterTest removes a single-test TiDB container when the test ends.
func removeTiDBAfterTest(t *testing.T, containerName string) {
	t.Helper()
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), provisionTimeout)
		defer cancel()
		if err := removeContainers(cleanup, []string{containerName}); err != nil {
			t.Errorf("remove empty TiDB %s: %v", containerName, err)
		}
	})
}
