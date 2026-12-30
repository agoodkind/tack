// Package tidbtest configures the TiDB test engine with Tack migrations.
package tidbtest

import (
	"goodkind.io/tack/adapters/tidb/migration"
	"goodkind.io/tack/testenv"
)

// Engine opens TiDB pools and applies Tack migrations for tests.
var Engine = testenv.TiDBFixture{
	NewPool: migration.NewPool,
	Migrate: migration.Migrate,
}
