package ops

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"goodkind.io/tack/core/config"
)

// fdbBackupStatusText reads combined live-cluster status. BackupURL includes
// credentials; callers must redact output before logging or printing it.
func fdbBackupStatusText(ctx context.Context, backup *backupCtx) (string, error) {
	res, err := runOneShot(
		ctx,
		backup.Cli,
		backup.Log,
		runOneShotOptions{
			Image:      backup.Cfg.BackupFDBImage,
			Network:    backup.Cfg.BackupFDBNetwork,
			Entrypoint: []string{"/usr/bin/fdbbackup"},
			Cmd: []string{
				string(retentionFDBStatus),
				"-C",
				"/etc/foundationdb/fdb.cluster",
			},
			Env:        []string{"FDB_CLUSTER_FILE=/etc/foundationdb/fdb.cluster"},
			Binds:      []string{fdbClusterReadOnlyBind(backup.Cfg)},
			ExtraHosts: nil,
			Name:       "",

			User:          "",
			PrivateFiles:  nil,
			PrivateOutput: false,
		},
	)
	if err != nil {
		return "", err
	}

	output := res.Stdout + "\n" + res.Stderr
	if res.ExitCode != 0 {
		wrapped := fmt.Errorf(
			"%w (exit %d): %s",
			errFDBBackupStatus,
			res.ExitCode,
			redactSecret(backup.Cfg, strings.TrimSpace(output)),
		)
		backup.Log.ErrorContext(
			ctx,
			"backup.fdb.status_failed",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	return output, nil
}

// fdbBackupActive checks the default tag's active destination in memory without
// logging credential-bearing URLs. Infrastructure failures permit a subsequent
// start attempt; active backups at different destinations return a refusal.
func fdbBackupActive(ctx context.Context, backup *backupCtx) (bool, error) {
	status, err := fdbBackupStatusText(ctx, backup)
	if err != nil {
		return false, err
	}

	return fdbBackupActiveFromStatus(backup.Cfg, status)
}

func fdbBackupActiveFromStatus(cfg *config.Config, status string) (bool, error) {
	out := strings.ToLower(status)
	active := strings.Contains(out, "is in progress") ||
		strings.Contains(out, "restorable but continuing") ||
		strings.Contains(out, "is running")
	if !active {
		return false, nil
	}

	backupURL, found := fdbBackupURLFromStatus(status)
	if !found {
		return false, errFDBBackupDestinationMismatch
	}

	if !fdbBackupURLMatchesDestination(cfg, backupURL) {
		return false, errFDBBackupDestinationMismatch
	}

	return true, nil
}

func fdbBackupURLFromStatus(status string) (string, bool) {
	for line := range strings.SplitSeq(status, "\n") {
		key, value, found := strings.Cut(line, ":")
		if found && strings.EqualFold(strings.TrimSpace(key), "BackupURL") {
			backupURL := strings.TrimSpace(value)

			return backupURL, backupURL != ""
		}
	}

	return "", false
}

func fdbBackupURLMatchesDestination(cfg *config.Config, backupURL string) bool {
	parsedBackupURL, err := url.Parse(backupURL)
	if err != nil {
		return false
	}

	configuredHost, _, err := blobstoreHostMapping(cfg.BackupS3Endpoint)
	if err != nil {
		return false
	}

	parsedConfiguredHost, err := url.Parse("blobstore://" + configuredHost)
	if err != nil {
		return false
	}

	// Full authority comparison includes the port. Matching only hostname and
	// bucket could incorrectly accept an active backup on another port.
	authorityMatches := strings.EqualFold(parsedBackupURL.Host, parsedConfiguredHost.Host)
	bucketMatches := parsedBackupURL.Query().Get("bucket") == cfg.BackupS3BucketMain

	return parsedBackupURL.Scheme == "blobstore" && authorityMatches && bucketMatches
}
