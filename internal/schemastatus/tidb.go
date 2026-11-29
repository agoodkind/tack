package schemastatus

import (
	"context"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/adapters/tidb"
	"goodkind.io/tack/internal/audit"
)

// ApplyTiDBRecorded saves the planned and observed TiDB migration versions.
//
// ApplyTiDBRecorded applies the version guard before it records the range.
//
//	applied, details, err := ApplyTiDBRecorded(ctx, dsn, guard, steps)
func ApplyTiDBRecorded(
	ctx context.Context,
	dsn string,
	guard Guard,
	steps audit.StepRecorder,
) (int64, audit.OutcomeDetails, error) {
	read := func() (Status, error) { return readTiDBStatus(ctx, dsn) }
	migrate := func(target int64) error { return tidb.MigrateTo(ctx, dsn, target) }

	return applyRecorded(ctx, guard, steps, read, migrate)
}

// ReadTiDBOutput reports the applied and pending TiDB migrations.
//
// ReadTiDBOutput formats the report without changing migration state.
//
//	output, err := ReadTiDBOutput(ctx, dsn, true)
func ReadTiDBOutput(
	ctx context.Context,
	dsn string,
	jsonOutput bool,
) (audit.OperatorReadOutput, error) {
	status, err := readTiDBStatus(ctx, dsn)

	return formatOutput(ctx, status, err, jsonOutput)
}

func readTiDBStatus(ctx context.Context, dsn string) (Status, error) {
	migrations, err := tidb.Migrations()
	if err != nil {
		slog.ErrorContext(ctx, "schemastatus.tidb_migrations_failed", slog.Any("err", err))

		return Status{}, fmt.Errorf("read TiDB migrations: %w", err)
	}

	readVersion := func() (bool, int64, error) { return tidb.AppliedVersion(ctx, dsn) }

	return readStatus(ctx, migrations, readVersion)
}
