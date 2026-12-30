package schemastatus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"goodkind.io/tack/core/audit"
)

const (
	migrationsReference = "database/migrations"
	// guardRefusedCode is the error code for a run that fails a version
	// requirement before applying any migration.
	guardRefusedCode     = "version_guard_refused"
	statusUnreadableCode = "migration_state_unreadable"
	// migrationFailedCode is the error code of a run that stopped before the
	// target version.
	migrationFailedCode = "migration_failed"
)

// MigrationsTarget returns the external target of the database migration
// state.
//
// The reference identifies migration state independently of any product
// node.
//
//	audit.Target{Reference: "database/migrations"}
func MigrationsTarget() audit.Target {
	return audit.Target{
		Kind:         audit.TargetKindExternal,
		NodeType:     "",
		Reference:    migrationsReference,
		Name:         "",
		URI:          "",
		RelationType: "",
		ID:           uuid.Nil,
		SourceID:     uuid.Nil,
		TargetID:     uuid.Nil,

		OwnerID: uuid.UUID{},
	}
}

// migrationRange contains the migration plan that BeginStep saves before
// the run.
type migrationRange struct {
	FromVersion int64       `json:"from_version"`
	ToVersion   int64       `json:"to_version"`
	ImageCommit string      `json:"image_commit"`
	Migrations  []Migration `json:"migrations"`
}

// migrationResult is the evidence that the step saves after the run: the
// applied version that the database reports.
type migrationResult struct {
	AppliedVersion int64 `json:"applied_version"`
}

func applyRecorded(
	ctx context.Context,
	guard Guard,
	steps audit.StepRecorder,
	read func() (Status, error),
	migrate func(int64) error,
) (int64, audit.OutcomeDetails, error) {
	before, err := read()
	if err != nil {
		return 0, failedOutcome(audit.OutcomeFailed, statusUnreadableCode, err), err
	}

	target, err := Target(ctx, before, guard)
	if err != nil {
		return 0, failedOutcome(audit.OutcomeRefused, guardRefusedCode, err), err
	}

	planned := plannedMigrations(before, target)
	if len(planned) == 0 {
		return before.AppliedVersion, completedOutcome(), nil
	}

	evidence, err := json.Marshal(migrationRange{
		FromVersion: before.AppliedVersion,
		ToVersion:   target,
		ImageCommit: before.ImageCommit,
		Migrations:  planned,
	})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"schemastatus.evidence_encode_failed",
			slog.String("err", err.Error()),
		)

		return 0, failedOutcome(audit.OutcomeFailed, migrationFailedCode, err), fmt.Errorf(
			"encode the migration range evidence: %w",
			err,
		)
	}

	step := audit.ExternalStep(rangeTarget(before.AppliedVersion, target), evidence)
	if err := steps.BeginStep(ctx, step); err != nil {
		slog.ErrorContext(ctx, "schemastatus.step_record_failed", slog.String("err", err.Error()))

		return 0, failedOutcome(audit.OutcomeFailed, migrationFailedCode, err), fmt.Errorf(
			"record the migration range: %w",
			err,
		)
	}

	slog.InfoContext(
		ctx,
		"schemastatus.apply_started",
		slog.Int64("applied_version", before.AppliedVersion),
		slog.Int64("target_version", target),
	)
	migrateErr := migrate(target)
	after, readErr := read()
	if readErr != nil {
		return 0, failedOutcome(
			audit.OutcomeIncomplete,
			statusUnreadableCode,
			readErr,
		), errors.Join(migrateErr, readErr)
	}

	details := observedOutcome(planned, after.AppliedVersion, target, migrateErr)
	result, err := json.Marshal(migrationResult{AppliedVersion: after.AppliedVersion})
	if err != nil {
		slog.ErrorContext(
			ctx,
			"schemastatus.evidence_encode_failed",
			slog.String("err", err.Error()),
		)

		return 0, details, fmt.Errorf("encode the migration result evidence: %w", err)
	}

	if err := steps.FinishStep(ctx, audit.FinishedStep(step, details, result)); err != nil {
		slog.ErrorContext(ctx, "schemastatus.step_record_failed", slog.String("err", err.Error()))

		return 0, details, errors.Join(
			migrateErr,
			fmt.Errorf("record the migration result: %w", err),
		)
	}

	return applyResult(ctx, after.AppliedVersion, target, details, migrateErr)
}
