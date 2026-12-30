// Package telemetry centralises observability for the tack server. The
// logging stack lives in goodkind.io/gklog. This package is a thin wrapper
// that wires environment-driven configuration, exposes the few helpers
// legacy call sites depend on, and adds tack-specific concerns
// (the Op timer, expvar counters, the Tracer stub).
package telemetry

import (
	"errors"
	"io"
	"log/slog"
	"strings"

	"goodkind.io/gklog"
	gkcontrol "goodkind.io/gklog/telemetry"
	"goodkind.io/gklog/trace"
)

const tackInstrumentationName = "goodkind.io/tack/core/telemetry"

var errMissingLogSink = errors.New("logging requires stdout or at least one log file")

// LogConfig is what Setup needs to wire gklog. Every field is taken
// verbatim from the caller. Setup never branches on environment names. The
// dev-vs-prod difference lives entirely in the env vars consumed by
// internal/config.
type LogConfig struct {
	// Level is the minimum log level. Empty defers to gklog's default
	// (debug). Accepted values: "debug", "info", "warn", "error".
	Level string

	// JSONFile is the JSON-line log path. Empty disables JSON-file output.
	JSONFile string
	// TextFile is the human-readable text log path. Empty disables it.
	TextFile string
	// DisableStdout suppresses the stdout JSON handler. Production usually
	// wants stdout enabled so journald scrapes it; CLI-style processes
	// where stdout is part of a contract may want it off.
	DisableStdout bool

	// MaxSizeMB caps each rotated log file. Zero defers to gklog's default.
	MaxSizeMB int
	// MaxBackups limits the number of rotated files to keep. Zero means
	// keep them all forever (gklog passes 0 through to lumberjack as
	// unlimited). Set to 0 in dev configs to retain history.
	MaxBackups int
	// MaxAgeDays caps rotated-file age. Zero means keep forever.
	MaxAgeDays int

	// OTELEndpoint enables OTLP trace export when non-empty.
	OTELEndpoint string

	// Env is the deployment environment name the process runs as. It rides
	// on every record as the "env" attribute, the way the build does, so a
	// line read out of a log names the environment that wrote it (TACK-263).
	Env string
}

// Setup initializes the global slog logger via gklog.
//
// Returns an [io.Closer] the caller must Close on shutdown. Setup is a thin
// pass-through: it does not look at env names, hardcoded paths, or any
// process state. All policy lives in the config file or env vars that
// populate LogConfig.
//
//	Effect: The logger closes its output.
func Setup(cfg LogConfig) (io.Closer, error) {
	logger, closer, err := buildLogger(cfg, nil)
	if err != nil {
		return nil, err
	}

	traceCloser, err := trace.Setup(traceOptions(cfg.OTELEndpoint))
	if err != nil {
		return nil, setupError("set up tracing", err, closer)
	}

	slog.SetDefault(logger)

	return multiCloser{closers: []io.Closer{closer, traceCloser}}, nil
}

func buildLogger(cfg LogConfig, control *gkcontrol.LogControl) (*slog.Logger, io.Closer, error) {
	jsonFile := strings.TrimSpace(cfg.JSONFile)
	textFile := strings.TrimSpace(cfg.TextFile)
	if err := ensureDir(jsonFile); err != nil {
		return nil, nil, err
	}

	if err := ensureDir(textFile); err != nil {
		return nil, nil, err
	}

	rotation := gklog.RotationConfig{
		MaxSizeMB:  cfg.MaxSizeMB,
		MaxBackups: cfg.MaxBackups,
		MaxAgeDays: cfg.MaxAgeDays,

		Compress:  nil,
		LocalTime: nil,
	}
	level := parseLogLevel(cfg.Level)
	if control != nil {
		level = slog.LevelDebug
	}

	var handlers []slog.Handler

	if !cfg.DisableStdout {
		handlers = append(handlers, gklog.StdoutJSON(level))
	}

	if jsonFile != "" {
		handlers = append(handlers, gklog.FileJSON(jsonFile, level, rotation))
	}

	if textFile != "" {
		handlers = append(handlers, gklog.FileText(textFile, "tack", rotation))
	}

	if len(handlers) == 0 {
		return nil, nil, errMissingLogSink
	}

	if control != nil {
		for index, handler := range handlers {
			handlers[index] = control.Handler(handler)
		}
	}

	logger, closer := gklog.New(gklog.Config{
		BuildVersion: buildVersion(),
		Handlers:     handlers,
	})

	return logger.With(slog.String("env", cfg.Env)), closer, nil
}
