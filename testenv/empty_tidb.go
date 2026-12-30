package testenv

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"testing"

	"github.com/go-sql-driver/mysql"
)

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
func (fixture TiDBFixture) StartEmptyTiDB(t *testing.T) string {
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
	if err := fixture.waitForTiDB(ctx, dsn); err != nil {
		t.Fatalf("start empty TiDB: %v", err)
	}

	slog.InfoContext(ctx, "testenv.tidb.empty_ready", slog.String("container", started.name))

	return dsn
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
