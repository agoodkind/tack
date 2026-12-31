// Package command runs audited Tack commands.
package command

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/telemetry"
	"goodkind.io/tack/core/version"
	"goodkind.io/tack/runtime/cli"
)

// Root configures identity and audit flags for a Tack executable.
//
// `tack` registers `serve` on this root. `tack-ops` registers administrative
// commands on its own root.
//
//	&cobra.Command{Use: "tack"}
func Root(factory *cli.Factory, name, description string) *cobra.Command {
	root := &cobra.Command{
		Use:           name,
		Short:         description,
		Version:       version.Tag(),
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetIn(factory.In)
	root.SetOut(factory.Out)
	root.SetErr(factory.Err)
	root.CompletionOptions.DisableDefaultCmd = true
	factory.RegisterGlobalFlags(root)
	factory.SetOperatorIdentitySource(cli.NewOperatorSource(factory))

	return root
}

// Run executes a command and returns its exit code.
//
// The builder registers commands before Run configures telemetry and audit.
//
//	0
func Run(build func(*cli.Factory) *cobra.Command) int {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)

		return 1
	}

	// Mint a per-invocation request id so every command's output and logs share
	// a request_id alongside the span's trace_id and span_id.
	requestID := uuid.NewString()
	factory := cli.System(cfg)
	root := build(factory)
	target, _, findErr := root.Find(os.Args[1:])
	server := root.Runnable() && findErr == nil &&
		(target == root || target.Name() == serveCommandName)
	commandName := root.Name()
	if findErr == nil {
		commandName = strings.TrimPrefix(target.CommandPath(), root.Name()+" ")
	}

	logs := processLogFiles(cfg, server, commandName, requestID)
	logConfig := telemetry.LogConfig{
		Level:         cfg.LogLevel,
		JSONFile:      logs.JSONFile,
		TextFile:      logs.TextFile,
		DisableStdout: cfg.LogDisableStdout,
		MaxSizeMB:     cfg.LogMaxSizeMB,
		MaxBackups:    cfg.LogMaxBackups,
		MaxAgeDays:    cfg.LogMaxAgeDays,
		OTELEndpoint:  cfg.OTELEndpoint,
		Env:           cfg.Env,
	}

	var closer io.Closer
	if server {
		closer, err = telemetry.SetupServer(logConfig, cfg.PyroscopeAddress, cfg.MetricEndpoint)
	} else {
		closer, err = telemetry.Setup(logConfig)
	}

	if err != nil {
		slog.Error("telemetry.setup", "err", err)

		return 1
	}

	defer func() {
		if closer != nil {
			_ = closer.Close()
		}
	}()
	slog.Info(
		"server.startup",
		slog.String("version", version.Tag()),
		slog.String("commit", version.Commit()),
	)

	configureAuditOutbox(factory)

	defer factory.CloseAuditOutbox()
	ctx, span := telemetry.StartSpan(context.Background(), "cli")
	defer span.End()
	ctx = telemetry.WithRequestMetadata(ctx, requestID)
	ctx = telemetry.WithTraceLogger(ctx)
	// Log one correlated line per invocation so a command's output envelope
	// trace_id can be matched against the run's log trail.
	telemetry.L(ctx).InfoContext(ctx, "cli.start")
	if logs.CommandDir != "" {
		if removeExpiredCommandLogs(ctx, logs.CommandDir, cfg.LogMaxAgeDays) != nil {
			return 1
		}
	}

	root.SetContext(ctx)
	if err := root.Execute(); err != nil {
		code := exitCodeOf(err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"cli.failed",
			slog.String("err", err.Error()),
			slog.Int("code", code),
		)

		return code
	}

	return 0
}

// exitCodeOf returns a command error's OperatorExitStatus, or 1 by default.
// The method distinguishes failures such as a restore marker write error that
// must not trigger another restore. Other process exit statuses, including
// exec.ExitError values, do not determine this process's status.
func exitCodeOf(err error) int {
	var coded interface{ OperatorExitStatus() int }
	if errors.As(err, &coded) {
		return coded.OperatorExitStatus()
	}

	return 1
}
