package tidbcutover

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"goodkind.io/tack/internal/config"
)

const (
	// StagePrepare migrates TiDB, provisions logins, verifies isolation, and
	// seeds point-in-time restore drill markers.
	StagePrepare = "prepare"
	// StageVerifyRestore verifies a restored TiDB cluster and drops the drill
	// database on the primary TiDB cluster.
	StageVerifyRestore = "verify-restore"
)

var (
	// ErrBackend reports a non-TiDB SQL backend configuration.
	ErrBackend = errors.New(
		"set TACK_SQL_BACKEND=tidb and DATABASE_URL to the TiDB migration account",
	)
	// ErrInvalidStage reports an unsupported cutover stage name.
	ErrInvalidStage = errors.New("stage must be prepare or verify-restore")
)

// Result holds the structured JSON report for once-tidb-cutover.
type Result struct {
	// Stage records whether prepare or verify-restore ran.
	Stage string `json:"stage"`
	// DryRun indicates whether mutations were skipped.
	DryRun bool `json:"dry_run"`
	// MigrationPresent reports whether goose migration history exists.
	MigrationPresent bool `json:"migration_present"`
	// MigrationVersion reports the highest applied TiDB schema version.
	MigrationVersion int64 `json:"migration_version"`
	// OutboxGroups reports the verified audit.outbox_groups row count.
	OutboxGroups int `json:"outbox_groups,omitempty"`
	// Logins lists each configured service username and role without secrets.
	Logins []string `json:"logins,omitempty"`
	// RestoredAt records the RFC3339 cutoff timestamp captured in prepare.
	RestoredAt string `json:"restored_at,omitempty"`
	// Markers lists marker keys observed in restore_drill.pitr_markers.
	Markers []string `json:"markers,omitempty"`
	// DrillDropped reports whether restore_drill was dropped on primary TiDB.
	DrillDropped bool `json:"drill_dropped,omitempty"`
}

// Run executes either the prepare or verify-restore cutover stage.
//
// Callers select dryRun=true to inspect state without modifying TiDB, or
// dryRun=false to apply migrations, logins, probes, and marker updates.
//
//   - Stage "prepare" migrates, provisions logins, checks isolation, and
//     seeds restore_drill.pitr_markers.
//   - Stage "verify-restore" validates a restored cluster and drops
//     restore_drill on the primary cluster.
//   - Any other stage returns ErrInvalidStage before opening connections.
func Run(ctx context.Context, cfg *config.Config, stage string, dryRun bool) (Result, error) {
	if cfg.SQLBackend != config.SQLBackendTiDB {
		return Result{}, ErrBackend
	}

	switch stage {
	case StagePrepare:
		return runPrepare(ctx, cfg, dryRun)
	case StageVerifyRestore:
		return runVerifyRestore(ctx, cfg, dryRun)
	default:
		slog.ErrorContext(
			ctx,
			"tidb.cutover.stage_invalid",
			slog.String("stage", stage),
			slog.String("err", ErrInvalidStage.Error()),
		)

		return Result{}, fmt.Errorf("%w: %q", ErrInvalidStage, stage)
	}
}

func newResult(stage string, dryRun bool, logins []string) Result {
	return Result{
		Stage:            stage,
		DryRun:           dryRun,
		MigrationPresent: false,
		MigrationVersion: 0,
		OutboxGroups:     0,
		Logins:           logins,
		RestoredAt:       "",
		Markers:          nil,
		DrillDropped:     false,
	}
}

func loginLabels(logins []LoginSpec) []string {
	labels := make([]string, 0, len(logins))
	for _, login := range logins {
		labels = append(labels, login.Username+"("+login.Role+")")
	}

	return labels
}
