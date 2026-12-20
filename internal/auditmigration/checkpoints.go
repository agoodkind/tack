package auditmigration

import (
	"context"
	"database/sql"
	"log/slog"
)

const checkpointTableName = "audit.migration_checkpoints"

type tableCheckpoint struct {
	sourceRows int64
	targetRows int64
}

func ensureCheckpointTable(ctx context.Context, target *sql.DB) error {
	const statement = `
		CREATE TABLE IF NOT EXISTS ` + checkpointTableName + ` (
			table_name VARCHAR(128) NOT NULL PRIMARY KEY,
			source_rows BIGINT NOT NULL,
			target_rows BIGINT NOT NULL,
			completed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
		)
	`

	if _, err := target.ExecContext(ctx, statement); err != nil {
		return databaseFailure("create TiDB checkpoint table", err)
	}

	return nil
}

func loadCheckpoints(ctx context.Context, target *sql.DB) (map[string]tableCheckpoint, error) {
	const query = `
		SELECT table_name, source_rows, target_rows
		FROM ` + checkpointTableName

	rows, err := target.QueryContext(ctx, query)
	if err != nil {
		return nil, databaseFailure("load TiDB copy checkpoints", err)
	}

	defer func() { _ = rows.Close() }()

	checkpoints := make(map[string]tableCheckpoint)

	for rows.Next() {
		var tableName string
		var checkpoint tableCheckpoint
		if err := rows.Scan(
			&tableName,
			&checkpoint.sourceRows,
			&checkpoint.targetRows,
		); err != nil {
			return nil, databaseFailure("scan TiDB copy checkpoint", err)
		}

		checkpoints[tableName] = checkpoint
	}

	if err := rows.Err(); err != nil {
		return nil, databaseFailure("read TiDB copy checkpoints", err)
	}

	return checkpoints, nil
}

func saveCheckpoint(
	ctx context.Context,
	target *sql.DB,
	tableName string,
	sourceRows int64,
	targetRows int64,
) error {
	const statement = `
		INSERT INTO ` + checkpointTableName + ` (table_name, source_rows, target_rows, completed_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP(6))
		ON DUPLICATE KEY UPDATE
			source_rows = VALUES(source_rows),
			target_rows = VALUES(target_rows),
			completed_at = CURRENT_TIMESTAMP(6)
	`

	if _, err := target.ExecContext(ctx, statement, tableName, sourceRows, targetRows); err != nil {
		return databaseFailure("save TiDB copy checkpoint for "+tableName, err)
	}

	return nil
}

func clearCheckpointTable(ctx context.Context, target *sql.DB) error {
	const statement = "DROP TABLE IF EXISTS " + checkpointTableName

	if _, err := target.ExecContext(ctx, statement); err != nil {
		return databaseFailure("drop TiDB checkpoint table", err)
	}

	return nil
}

func tryResumeTable(
	ctx context.Context,
	source sourcePool,
	target *sql.DB,
	table copyTable,
	execute bool,
	checkpoints map[string]tableCheckpoint,
) (TableCopy, bool, error) {
	empty := TableCopy{Table: table.target, Source: 0, Target: 0}
	if !execute {
		return empty, false, nil
	}

	checkpoint, found := checkpoints[table.target]
	if !found {
		return empty, false, nil
	}

	return resumeCheckpointedTable(ctx, source, target, table, checkpoint)
}

func resumeCheckpointedTable(
	ctx context.Context,
	source sourcePool,
	target *sql.DB,
	table copyTable,
	checkpoint tableCheckpoint,
) (TableCopy, bool, error) {
	empty := TableCopy{Table: table.target, Source: 0, Target: 0}

	sourceCount, err := countSourceTable(ctx, source, table)
	if err != nil {
		return empty, false, err
	}

	targetCount, err := countTargetTable(ctx, target, table)
	if err != nil {
		return empty, false, err
	}

	if sourceCount != checkpoint.sourceRows || targetCount != checkpoint.targetRows ||
		sourceCount != targetCount {
		return empty, false, nil
	}

	slog.InfoContext(
		ctx,
		"audit.copy.table_resumed",
		slog.String("table", table.target),
		slog.Int64("rows", sourceCount),
	)

	return TableCopy{Table: table.target, Source: sourceCount, Target: targetCount}, true, nil
}
