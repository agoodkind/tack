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

// tidbCommand starts a single-node in-memory unistore TiDB engine for
// tests.
var tidbCommand = []string{
	"--store=unistore",
	"--path=",
}

// TiDBFixture supplies the pool and migration functions for TiDB tests.
type TiDBFixture struct {
	NewPool func(context.Context, string) (*sql.DB, error)
	Migrate func(context.Context, string) error
}

var tidbState provisioned

// TiDB returns the connection string for this process's migrated TiDB
// engine.
//
// The first call in a process starts one TiDB container from
// docker-compose.yml and applies every embedded TiDB migration. Later
// calls in the same process return the same root connection string so
// tests can create isolated logins.
//
//   - Under `go test -short`, TiDB skips the calling test.
//   - When Docker is reachable, TiDB returns a MySQL DSN such as
//     `root@tcp(172.18.0.2:4000)/tack?tls=false`.
func (fixture TiDBFixture) TiDB(t T) string {
	t.Helper()
	skipWhenShort(t)

	return tidbState.get(t, fixture.provisionTiDB)
}

// TiDBPool opens a TiDB connection pool at dsn and closes it on test
// cleanup.
//
// It requires a [testing.TB] because [T] does not provide Cleanup
// registration.
//
//   - A valid connection opens a pool that cleanup closes after the test.
//   - A connection failure stops the test immediately.
func (fixture TiDBFixture) TiDBPool(tb testing.TB, dsn string) *sql.DB {
	tb.Helper()
	pool, err := fixture.NewPool(tb.Context(), dsn)
	if err != nil {
		tb.Fatalf("open the TiDB pool: %v", err)
	}

	tb.Cleanup(func() { _ = pool.Close() })

	return pool
}

// provisionTiDB starts this process's TiDB engine, migrates it, and
// returns its MySQL connection string.
func (fixture TiDBFixture) provisionTiDB(ctx context.Context) (string, error) {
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
	if err := fixture.waitForTiDB(ctx, dsn); err != nil {
		return "", err
	}

	if err := fixture.migrateTiDB(ctx, dsn); err != nil {
		return "", err
	}

	slog.InfoContext(ctx, "testenv.tidb.ready", slog.String("container", started.name))

	return dsn, nil
}

// waitForTiDB polls until the engine answers a query as root, or fails
// when ctx ends with the last probe's error.
func (fixture TiDBFixture) waitForTiDB(ctx context.Context, dsn string) error {
	for {
		lastErr := fixture.probeTiDB(ctx, dsn)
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

// probeTiDB attempts a connection and query within a timeout. Startup
// failures produce debug logs and return error text for the final deadline
// error.
func (fixture TiDBFixture) probeTiDB(ctx context.Context, dsn string) error {
	probeCtx, cancel := context.WithTimeout(ctx, tidbProbeTimeout)
	defer cancel()
	pool, err := fixture.NewPool(probeCtx, dsn)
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
func (fixture TiDBFixture) migrateTiDB(ctx context.Context, dsn string) error {
	if err := fixture.Migrate(ctx, dsn); err != nil {
		slog.ErrorContext(ctx, "testenv.tidb.migrate_failed", slog.String("err", err.Error()))

		return fmt.Errorf("migrate the test TiDB engine: %w", err)
	}

	return nil
}
