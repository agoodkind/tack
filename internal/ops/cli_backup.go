package ops

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// backupCommand builds commands for bucket and schedule initialization,
// staleness checks, restore version lookup, and backup retention.
func backupCommand(factory *cli.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Manage production datastore backups",
		Long: "Subcommands initialize an object-store bucket and FoundationDB recovery " +
			"schedules, check staleness, look up restore versions, and apply retention.",
	}
	clispec.AttachRead(
		cmd,
		factory,
		singletonReadSpec(audit.VerbOpsBackup, "backup"),
		emptyCommandInput,
		func(context.Context) (audit.OperatorReadOutput, error) {
			return audit.OperatorReadOutput{}, backupSubcommandRequiredError{
				Commands: strings.Join(backupSubcommandNames(cmd), ", "),
			}
		},
	)
	cmd.AddCommand(
		backupLeaf(
			factory,
			"buckets-init",
			"Idempotently create the SeaweedFS S3 backup bucket",
			audit.VerbOpsBackupBucketsInit,
			runBackupBucketsInitRecorded,
		),
		backupLeaf(
			factory,
			"fdb-continuous-init",
			"Start the FoundationDB continuous backup session (idempotent)",
			audit.VerbOpsBackupFDBContinuousInit,
			runBackupFDBContinuousInitRecorded,
		),
		backupStalenessCheckCommand(factory),
		backupFDBRestoreVersionCommand(factory),
		backupRetentionCommand(factory),
	)
	cmd.SetHelpCommand(backupHelpCommand())
	cmd.InitDefaultHelpCmd()

	return cmd
}

func backupLeaf(
	factory *cli.Factory,
	use string,
	short string,
	verb audit.Verb,
	run func(context.Context, *config.Config, audit.StepRecorder) (audit.OutcomeDetails, error),
) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs}
	clispec.AttachExternal(
		cmd,
		factory,
		backupSpec(verb, use),
		emptyCommandInput,
		func(ctx context.Context, steps audit.StepRecorder) (audit.OutcomeDetails, error) {
			return run(ctx, factory.Cfg, steps)
		},
	)

	return cmd
}

// backupStalenessCheckCommand records the external check outcome before
// returning a stale verdict error.
func backupStalenessCheckCommand(factory *cli.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "staleness-check",
		Short: "Report how long ago each backup mechanism last succeeded, exiting nonzero past threshold",
		Args:  cobra.NoArgs,
	}
	spec := backupSpec(audit.VerbOpsBackupStalenessCheck, "staleness-check")
	clispec.AttachExternalCheck(
		cmd,
		factory,
		spec,
		emptyCommandInput,
		func(ctx context.Context, steps audit.StepRecorder) (clispec.CheckOutcome, error) {
			details, stale, err := runBackupStalenessCheckRecorded(
				ctx,
				factory.Cfg,
				cmd.OutOrStdout(),
				steps,
			)

			return clispec.CheckOutcome{Details: details, Verdict: stale}, err
		},
	)

	return cmd
}

// backupFDBRestoreVersionCommand converts a time to an FDB restore version
// using only object storage. It does not require the source cluster, which may
// be unavailable after a total loss (TACK-468).
func backupFDBRestoreVersionCommand(factory *cli.Factory) *cobra.Command {
	var timestamp string
	cmd := &cobra.Command{
		Use:   "restore-version",
		Short: "Convert a moment into the FoundationDB version to restore to, from the object store alone",
		Args:  cobra.NoArgs,
	}
	cmd.Flags().StringVar(
		&timestamp,
		"at",
		"",
		"the moment to restore to, as RFC 3339 (2026-08-30T01:07:23Z) or 2026/08/30.01:07:23+0000 (default: now)",
	)
	clispec.AttachAudit(
		cmd,
		factory,
		audit.Spec{
			Verb:                       string(audit.VerbOpsBackupFDBRestoreVersion),
			Reads:                      true,
			Mutates:                    false,
			Atomic:                     false,
			CreatesAuditInfrastructure: false,
			Class:                      "",
			Targets:                    nil,
			SafeInput:                  nil,
		},
		func(ctx context.Context) error {
			want := opsNow().UTC()
			if timestamp != "" {
				parsed, err := parseFDBTargetTime(timestamp)
				if err != nil {
					return err
				}

				want = parsed
			}

			return RunBackupFDBRestoreVersion(ctx, factory.Cfg, want, cmd.OutOrStdout())
		},
	)

	return cmd
}

func backupHelpCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			parent := cmd.Parent()
			if len(args) == 0 {
				return parent.Help()
			}

			for _, child := range parent.Commands() {
				if child.Name() == args[0] {
					return child.Help()
				}
			}

			return &opsError{message: fmt.Sprintf("unknown backup help topic %q", args[0])}
		},
	}
}

// backupSubcommandNames lists registered subcommands for the refusal error.
func backupSubcommandNames(cmd *cobra.Command) []string {
	names := make([]string, 0, len(cmd.Commands()))
	for _, sub := range cmd.Commands() {
		names = append(names, strings.Fields(sub.Use)[0])
	}

	return names
}

type backupSubcommandRequiredError struct {
	Commands string
}

func (failure backupSubcommandRequiredError) Error() string {
	return fmt.Sprintf(
		"ops backup requires a subcommand (%s); the bare command does not run operations",
		failure.Commands,
	)
}
