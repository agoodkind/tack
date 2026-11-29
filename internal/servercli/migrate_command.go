package servercli

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/schemastatus"
	"goodkind.io/tack/migrations"
)

// migrateInput contains the inputs for a migration run. A zero flag value does
// not set a requirement.
type migrateInput struct {
	To         int `json:"to"`
	ExpectFrom int `json:"expect_from"`
}

func migrateSpec() audit.Spec {
	return audit.Spec{
		Atomic:                     false,
		Reads:                      false,
		CreatesAuditInfrastructure: false,

		Verb:      string(audit.VerbDatabaseMigrate),
		Mutates:   true,
		Class:     audit.OperationExternal,
		Targets:   migrationTargets,
		SafeInput: safeMigrateInput,
	}
}

func migrationStatusSpec() audit.Spec {
	return audit.Spec{
		Mutates:                    false,
		Atomic:                     false,
		CreatesAuditInfrastructure: false,

		Verb:      string(audit.VerbDatabaseMigrate),
		Reads:     true,
		Class:     audit.OperationRead,
		Targets:   migrationTargets,
		SafeInput: safeMigrateInput,
	}
}

func migrationTargets(context.Context, json.RawMessage) ([]audit.Target, error) {
	return []audit.Target{schemastatus.MigrationsTarget()}, nil
}

func safeMigrateInput(input json.RawMessage) (json.RawMessage, error) {
	return input, nil
}

// migrateCommand builds the migrate command. With --execute, the command
// applies migrations as an external operation. Without --execute, it uses
// RunAuditedRead to record the migration state read before printing the result.
func migrateCommand(factory *cli.Factory) *cobra.Command {
	options := migrateInput{To: 0, ExpectFrom: 0}
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Run database migrations against DATABASE_URL; without --execute, print the migration state",
		Args:  cobra.NoArgs,
	}
	cmd.Flags().IntVar(&options.To, "to", 0, "apply migrations through this version only")
	cmd.Flags().IntVar(
		&options.ExpectFrom,
		"expect-from",
		0,
		"refuse the run unless the database is at this migration version",
	)
	input := func() (json.RawMessage, error) {
		encoded, err := json.Marshal(options)
		if err != nil {
			slog.Error("migrate.input_encode_failed", slog.String("err", err.Error()))

			return nil, fmt.Errorf("migrate: encode the command input: %w", err)
		}

		return encoded, nil
	}
	clispec.AttachExternalPreview(
		cmd,
		factory,
		migrateSpec(),
		input,
		func(ctx context.Context, steps audit.StepRecorder) (audit.OutcomeDetails, error) {
			return runMigrations(ctx, factory, options, steps)
		},
		func(ctx context.Context) error {
			encoded, err := input()
			if err != nil {
				return err
			}

			return printMigrationStatus(ctx, factory, encoded)
		},
	)

	return cmd
}

// runMigrations applies migrations after checking the version requirements
// and prints the applied version.
func runMigrations(
	ctx context.Context,
	factory *cli.Factory,
	in migrateInput,
	steps audit.StepRecorder,
) (audit.OutcomeDetails, error) {
	guard := schemastatus.Guard{ExpectFrom: int64(in.ExpectFrom), To: int64(in.To)}
	var applied int64
	var details audit.OutcomeDetails
	var err error
	if factory.Cfg.SQLBackend == config.SQLBackendTiDB {
		applied, details, err = schemastatus.ApplyTiDBRecorded(
			ctx,
			factory.Cfg.DatabaseURL,
			guard,
			steps,
		)
	} else {
		applied, details, err = schemastatus.ApplyRecorded(
			ctx,
			factory.Cfg.DatabaseURL,
			migrations.FS,
			guard,
			steps,
		)
	}

	if err != nil {
		slog.ErrorContext(ctx, "migrate.failed", slog.String("err", err.Error()))

		return details, fmt.Errorf("migrate: %w", err)
	}

	if err := clispec.NewCLISink(factory).WriteText(
		ctx,
		fmt.Sprintf("migrations complete through version %d", applied),
	); err != nil {
		slog.ErrorContext(ctx, "migrate.output_failed", slog.String("err", err.Error()))

		return details, fmt.Errorf("migrate: write the result: %w", err)
	}

	return details, nil
}

func printMigrationStatus(ctx context.Context, factory *cli.Factory, input json.RawMessage) error {
	jsonOutput := factory.OutputFormat() == cli.FormatJSON
	payload, err := clispec.RunAuditedRead(
		ctx,
		factory,
		migrationStatusSpec(),
		input,
		func(ctx context.Context) (audit.OperatorReadOutput, error) {
			return readMigrationStatus(ctx, factory, jsonOutput)
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "migrate.status_failed", slog.String("err", err.Error()))

		return fmt.Errorf("migrate: read the migration state: %w", err)
	}

	sink := clispec.NewCLISink(factory)
	if jsonOutput {
		err = sink.WriteJSON(ctx, payload)
	} else {
		err = sink.WriteText(ctx, string(payload))
	}

	if err != nil {
		slog.ErrorContext(ctx, "migrate.status_output_failed", slog.String("err", err.Error()))

		return fmt.Errorf("migrate: write the migration state: %w", err)
	}

	return nil
}

func readMigrationStatus(
	ctx context.Context,
	factory *cli.Factory,
	jsonOutput bool,
) (audit.OperatorReadOutput, error) {
	var output audit.OperatorReadOutput
	var err error
	if factory.Cfg.SQLBackend == config.SQLBackendTiDB {
		output, err = schemastatus.ReadTiDBOutput(ctx, factory.Cfg.DatabaseURL, jsonOutput)
	} else {
		output, err = schemastatus.ReadOutput(
			ctx,
			factory.Cfg.DatabaseURL,
			migrations.FS,
			jsonOutput,
		)
	}

	if err != nil {
		slog.ErrorContext(ctx, "migrate.status_failed", slog.Any("err", err))

		return output, fmt.Errorf("read the migration state: %w", err)
	}

	return output, nil
}
