package schemastatus

import (
	"context"
	"fmt"
	"log/slog"

	tidbmigration "goodkind.io/tack/internal/adapters/tidb/migration"
	"goodkind.io/tack/internal/audit"
)

// ApplyTiDBRecorded saves the planned and observed TiDB migration versions.
//
// ApplyTiDBRecorded checks the expected starting version before recording
// or applying a migration range.
//
//   - Guard{ExpectFrom: 2, To: 3} refuses a database at version 1.
//   - For a database at version 2, that guard records and applies migration 3.
func ApplyTiDBRecorded(
	ctx context.Context,
	dsn string,
	guard Guard,
	steps audit.StepRecorder,
) (int64, audit.OutcomeDetails, error) {
	read := func() (Status, error) { return readTiDBStatus(ctx, dsn) }
	migrate := func(target int64) error { return tidbmigration.MigrateTo(ctx, dsn, target) }

	return applyRecorded(ctx, guard, steps, read, migrate)
}

// ReadTiDBOutput reports the applied and pending TiDB migrations.
//
// ReadTiDBOutput formats the report without changing migration state.
//
//   - With jsonOutput true, Payload contains a JSON status object.
//   - With jsonOutput false, Payload contains a text summary for the operator.
func ReadTiDBOutput(
	ctx context.Context,
	dsn string,
	jsonOutput bool,
) (audit.OperatorReadOutput, error) {
	status, err := readTiDBStatus(ctx, dsn)

	return formatOutput(ctx, status, err, jsonOutput)
}

func readTiDBStatus(ctx context.Context, dsn string) (Status, error) {
	migrations, err := tidbmigration.Migrations()
	if err != nil {
		slog.ErrorContext(ctx, "schemastatus.tidb_migrations_failed", slog.Any("err", err))

		return Status{}, fmt.Errorf("read TiDB migrations: %w", err)
	}

	readVersion := func() (bool, int64, error) { return tidbmigration.AppliedVersion(ctx, dsn) }

	return readStatus(ctx, migrations, readVersion)
}
