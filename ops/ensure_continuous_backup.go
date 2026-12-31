package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/moby/moby/client"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

var errFDBBackupDestinationMismatch = errors.New(
	"active FoundationDB backup targets a different destination",
)

var errFDBBackupStatus = errors.New("fdbbackup status failed")

// backupCtx stores runtime state for one continuous backup session.
type backupCtx struct {
	Cfg     *config.Config
	Cli     *client.Client
	Log     *slog.Logger
	RunID   string
	DestDir string
}

// RunBackupFDBContinuousInit starts an idempotent object-store backup
// session.
//
// The fdb-backup-agent service performs ongoing snapshot work. Provisioning
// and explicit fdb-continuous-init both require
// TACK_BACKUP_FDB_CONTINUOUS=true.
//
//	nil
func RunBackupFDBContinuousInit(ctx context.Context, cfg *config.Config) error {
	logger := telemetry.L(ctx)
	if !cfg.BackupFDBContinuous {
		err := errFdbContinuousInitRequiresTACKBACKUPFDBCONTINUOUS
		logger.ErrorContext(
			ctx,
			"backup.fdb.continuous_init_disabled",
			slog.String("err", err.Error()),
		)

		return err
	}

	cli, err := newDockerClient(ctx)
	if err != nil {
		return err
	}
	defer cli.Close()

	// Direct object-store backup does not use DestDir and binds only the
	// cluster file rather than a staged backup directory.
	backup := &backupCtx{
		Cfg:     cfg,
		Cli:     cli,
		Log:     logger,
		RunID:   opsNow().UTC().Format("20060102T150405Z"),
		DestDir: "",
	}
	logger.InfoContext(ctx, "backup.fdb.continuous_init.start", slog.String("run_id", backup.RunID))

	return ensureFDBContinuousSession(ctx, backup)
}

// ensureFDBContinuousSession accepts an active backup at the configured
// destination without another start. Destination URLs include credentials;
// echoed command output requires redaction before logging.
func ensureFDBContinuousSession(ctx context.Context, backup *backupCtx) error {
	// FoundationDB 7.4.6 rejects duplicate starts on the default tag.
	// The status check prevents issuing that start during repeated calls.
	active, statusErr := fdbBackupActive(ctx, backup)
	if errors.Is(statusErr, errFDBBackupDestinationMismatch) {
		backup.Log.ErrorContext(
			ctx,
			"backup.fdb.continuous_destination_mismatch",
			slog.String("err", statusErr.Error()),
		)

		return statusErr
	}

	if statusErr == nil && active {
		backup.Log.InfoContext(
			ctx,
			"backup.fdb.continuous_already_running",
			slog.String("bucket", backup.Cfg.BackupS3BucketMain),
		)

		return nil
	}

	cmd, binds, extraHosts, err := fdbBackupStartArgs(backup)
	if err != nil {
		return err
	}

	res, err := runOneShot(
		ctx,
		backup.Cli,
		backup.Log,
		runOneShotOptions{
			Image:      backup.Cfg.BackupFDBImage,
			Network:    backup.Cfg.BackupFDBNetwork,
			Entrypoint: []string{"/usr/bin/fdbbackup"},
			Cmd:        cmd,
			Env:        []string{"FDB_CLUSTER_FILE=/etc/foundationdb/fdb.cluster"},
			Binds:      binds,
			ExtraHosts: extraHosts,
			Name:       "",

			User:          "",
			PrivateFiles:  nil,
			PrivateOutput: false,
		},
	)
	if err != nil {
		wrapped := fmt.Errorf("run fdbbackup start: %w", err)
		backup.Log.ErrorContext(
			ctx,
			"backup.fdb.continuous_start_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	if res.ExitCode != 0 {
		combined := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
		wrapped := &opsError{
			message: fmt.Sprintf(
				"fdbbackup start exited %d: %s",
				res.ExitCode,
				redactSecret(backup.Cfg, combined),
			),
		}
		backup.Log.ErrorContext(
			ctx,
			"backup.fdb.continuous_start_failed",
			slog.String("err", wrapped.Error()),
		)

		return wrapped
	}

	backup.Log.InfoContext(
		ctx,
		"backup.fdb.continuous_started",
		slog.String("bucket", backup.Cfg.BackupS3BucketMain),
		slog.String("endpoint", backup.Cfg.BackupS3Endpoint),
		slog.Int("snapshot_interval_seconds", backup.Cfg.BackupFDBSnapshotInterval),
	)

	return nil
}
