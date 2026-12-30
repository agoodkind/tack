package config

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
	"goodkind.io/tack/core/telemetry"
)

// SearchRetentionSettings are the thresholds that start a full FoundationDB
// index replacement. Retired page records and their bytes stay in the
// serving index until a replacement builds a new one. The loader reads each
// value from the environment or its default and rejects a zero or negative
// value.
type SearchRetentionSettings struct {
	MaxRetiredPages  int64         `env:"OPENSEARCH_MAX_RETIRED_PAGES"        envDefault:"1000000"`
	MaxRetirementAge time.Duration `env:"OPENSEARCH_MAX_RETIREMENT_AGE"       envDefault:"168h"`
	MaxIndexBytes    int64         `env:"OPENSEARCH_MAX_INDEX_BYTES"          envDefault:"8589934592"`
	CheckInterval    time.Duration `env:"OPENSEARCH_RETENTION_CHECK_INTERVAL" envDefault:"10m"`
}

// LoadSearchRetentionSettings parses and validates the retention
// thresholds.
//
// The retention check can limit the age of retired documents.
//
//	OPENSEARCH_MAX_RETIREMENT_AGE=168h
func LoadSearchRetentionSettings(ctx context.Context) (SearchRetentionSettings, error) {
	var settings SearchRetentionSettings
	if err := env.Parse(&settings); err != nil {
		wrapped := fmt.Errorf("parse search retention settings: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.retention.config_failed",
			slog.String("err", wrapped.Error()),
		)

		return SearchRetentionSettings{}, wrapped
	}

	if settings.MaxRetiredPages <= 0 || settings.MaxRetirementAge <= 0 ||
		settings.MaxIndexBytes <= 0 ||
		settings.CheckInterval <= 0 {
		wrapped := errSearchRetentionThresholdsAndCheckIntervalMust
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.retention.config_failed",
			slog.String("err", wrapped.Error()),
		)

		return SearchRetentionSettings{}, wrapped
	}

	return settings, nil
}
