package ops

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
)

func retentionFDBCommand(
	ctx context.Context,
	cfg *config.Config,
	operation retentionFDBOperation,
	arguments ...string,
) (string, error) {
	command := append([]string{}, arguments...)
	if retentionFDBUsesSourceCluster[operation] {
		command = append(command, "-C", retentionFDBClusterFile)
	}

	return retentionFDBToolCommand(ctx, cfg, "fdbbackup", string(operation), command)
}

// retentionFDBToolCommand runs tool with operation as its first argument,
// followed by arguments, in a one-shot container. Errors name the tool and
// the operation.
func retentionFDBToolCommand(
	ctx context.Context,
	cfg *config.Config,
	tool string,
	operation string,
	arguments []string,
) (string, error) {
	if !filepath.IsAbs(cfg.OpsFDBClusterDir) {
		return "", errFoundationDBRetentionRequiresAnAbsoluteTACK
	}

	privateArguments, privateFiles, err := retentionFDBPrivateArguments(cfg, arguments)
	if err != nil {
		return "", err
	}

	label := tool + " " + operation
	extraHosts, err := blobstoreExtraHosts(cfg.BackupS3Endpoint)
	if err != nil {
		return "", err
	}

	cli, err := newDockerClient(ctx)
	if err != nil {
		return "", err
	}
	defer cli.Close()
	result, err := runOneShot(
		ctx,
		cli,
		telemetry.L(ctx),
		runOneShotOptions{
			Image:   cfg.BackupFDBImage,
			Network: cfg.BackupFDBNetwork,
			Entrypoint: []string{
				"/usr/bin/" + tool,
			},
			Cmd: append([]string{operation}, privateArguments...),
			Env: []string{
				"FDB_CLUSTER_FILE=" + retentionFDBClusterFile,
				"FDB_BLOB_CREDENTIALS=" + privateOneShotDirectory + "/" + retentionFDBAccountFileName,
			},
			Binds:         []string{cfg.OpsFDBClusterDir + ":/etc/foundationdb:ro"},
			ExtraHosts:    extraHosts,
			Name:          "",
			PrivateFiles:  privateFiles,
			PrivateOutput: true,

			User: "",
		},
	)
	if err != nil {
		if ctx.Err() != nil {
			wrapped := fmt.Errorf("FoundationDB retention %s: %w", label, ctx.Err())
			telemetry.L(ctx).ErrorContext(
				ctx,
				"backup.retention.fdb.command_failed",
				slog.String("err", wrapped.Error()),
			)

			return "", wrapped
		}

		wrapped := &opsError{
			message: fmt.Sprintf(
				"FoundationDB retention %s: %s",
				label,
				redactSecret(cfg, err.Error()),
			),
		}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"backup.retention.fdb.command_failed",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	output := strings.TrimSpace(result.Stdout + "\n" + result.Stderr)
	if result.ExitCode != 0 {
		wrapped := &opsError{
			message: fmt.Sprintf(
				"FoundationDB retention %s exited %d: %s",
				label,
				result.ExitCode,
				redactSecret(cfg, output),
			),
		}
		telemetry.L(ctx).ErrorContext(
			ctx,
			"backup.retention.fdb.command_failed",
			slog.String("err", wrapped.Error()),
		)

		return "", wrapped
	}

	return output, nil
}
