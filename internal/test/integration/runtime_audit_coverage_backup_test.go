//go:build runtimeaudit

package integration_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"goodkind.io/tack/internal/audit"
	"goodkind.io/tack/internal/config"
	"goodkind.io/tack/internal/testenv"
)

// coverageBackupConfig groups the object storage and TiDB configuration for
// backup and store command cases.
type coverageBackupConfig struct {
	cfg *config.Config
}

// startCoverageBackup prepares object storage and TiDB configuration for
// backup and store command cases.
func startCoverageBackup(t *testing.T) *coverageBackupConfig {
	t.Helper()
	bucket := testenv.ObjectStore(t)
	cfg := &config.Config{
		SQLBackend:         config.SQLBackendTiDB,
		DatabaseURL:        testenv.TiDB(t),
		BackupRoot:         t.TempDir(),
		BackupFDBNetwork:   "tack-testenv",
		BackupS3Endpoint:   bucket.Endpoint,
		BackupS3Region:     bucket.Region,
		BackupS3BucketMain: bucket.Bucket,
		BackupS3AccessKey:  bucket.AccessKey,
		BackupS3SecretKey:  bucket.SecretKey,
	}
	return &coverageBackupConfig{cfg: cfg}
}

// backupCommand prepares command input with the backup configuration's
// database, Docker network, and object storage settings. It disables
// continuous FoundationDB backups unless a case enables them.
func backupCommand(args ...string) func(*testing.T, *coverageEnv) commandInput {
	return func(_ *testing.T, env *coverageEnv) commandInput {
		backup := env.backup.cfg
		return commandInput{
			args:   args,
			outbox: nil,
			configure: func(cfg *config.Config) {
				cfg.SQLBackend, cfg.DatabaseURL, cfg.BackupRoot = backup.SQLBackend, backup.DatabaseURL, backup.BackupRoot
				cfg.BackupFDBNetwork, cfg.BackupFDBContinuous = backup.BackupFDBNetwork, false
				cfg.BackupS3Endpoint, cfg.BackupS3Region, cfg.BackupS3BucketMain = backup.BackupS3Endpoint, backup.BackupS3Region, backup.BackupS3BucketMain
				cfg.BackupS3AccessKey, cfg.BackupS3SecretKey = backup.BackupS3AccessKey, backup.BackupS3SecretKey
			},
		}
	}
}

// addBackupCommandCases adds backup command cases with their expected audit
// verbs and outcomes, including cases that expect command failure.
func addBackupCommandCases(cases map[string]coverageCase) {
	cases["command ops backup retention"] = commandCase(
		audit.VerbOpsBackupRetention,
		audit.OutcomeAttempted,
		backupCommand("ops", "backup", "retention"),
	)
	cases["command ops backup"] = withReadCheck(
		failingCommandCase(
			audit.VerbOpsBackup,
			audit.OutcomeAttempted,
			fixedCommand("ops", "backup"),
		),
		audit.VerbOpsBackup,
		audit.OutcomeAttempted,
		failedReadExpectation("backup"),
	)
	cases["command ops backup restore-version"] = commandCase(
		audit.VerbOpsBackupFDBRestoreVersion,
		audit.OutcomeAttempted,
		func(t *testing.T, env *coverageEnv) commandInput {
			env.writeVersionLog(t)
			return backupCommand(
				"ops",
				"backup",
				"restore-version",
				"--at",
				time.Now().UTC().Format(time.RFC3339),
			)(
				t,
				env,
			)
		},
	)
	cases["command ops backup staleness-check"] = failingCommandCase(
		audit.VerbOpsBackupStalenessCheck,
		audit.OutcomeAttempted,
		emptyBucketStalenessInput,
	)
	cases["command ops backup fdb-continuous-init"] = commandCase(
		audit.VerbOpsBackupFDBContinuousInit,
		audit.OutcomeAttempted,
		continuousInitInput,
	)
}

// emptyBucketStalenessInput initializes a new backup bucket that does not
// contain any backup. The staleness check reports a stale verdict as a
// command error.
func emptyBucketStalenessInput(t *testing.T, env *coverageEnv) commandInput {
	bucket := backupBucketConfig(testenv.ObjectStore(t))
	root := t.TempDir()
	settings := objectStoreSettings(bucket)
	configure := func(cfg *config.Config) {
		settings(cfg)
		cfg.BackupRoot = root
	}
	if _, output, err := env.command(t, configure, "ops", "backup", "buckets-init"); err != nil {
		t.Fatalf(
			"Bucket initialization failed; the staleness case requires an initialized empty bucket: %v\n%s",
			err,
			output,
		)
	}
	return commandInput{
		args:      []string{"ops", "backup", "staleness-check"},
		outbox:    nil,
		configure: configure,
	}
}

// writeVersionLog uploads a FoundationDB version point from one hour earlier to
// object storage for the restore-version case.
func (env *coverageEnv) writeVersionLog(t *testing.T) {
	t.Helper()
	backup := env.backup.cfg
	body, err := json.Marshal(map[string][]map[string]any{
		"points": {{"version": 1000, "at": time.Now().UTC().Add(-time.Hour)}},
	})
	if err != nil {
		t.Fatalf(
			"Version log encoding failed; the restore-version case requires a JSON version log: %v",
			err,
		)
	}
	client := objectStoreClient(testenv.ObjectStoreBucket{
		Endpoint:  backup.BackupS3Endpoint,
		Region:    backup.BackupS3Region,
		Bucket:    backup.BackupS3BucketMain,
		AccessKey: backup.BackupS3AccessKey,
		SecretKey: backup.BackupS3SecretKey,
	})
	if _, err := client.PutObject(
		t.Context(),
		&s3.PutObjectInput{
			Bucket: aws.String(backup.BackupS3BucketMain),
			Key:    aws.String("backup-status/fdb-versions.json"),
			Body:   bytes.NewReader(body),
		},
	); err != nil {
		t.Fatalf(
			"Version log upload failed; the restore-version case requires the log in object storage: %v",
			err,
		)
	}
}
