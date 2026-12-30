package config

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
	"goodkind.io/tack/core/telemetry"
)

const (
	searchPageByteMinimum   = 16
	searchPageByteMaximum   = 4096
	searchWorkerPageMaximum = 32
	searchWorkerByteMaximum = 5 * 1024 * 1024
	searchWorkerMaximum     = 32
	searchClassWeightMax    = 16
)

// SearchReplacementPauseLimit is how long an index replacement waits for a
// green target. The wait starts when the replacement pauses claims, or when
// it begins for a full replacement that creates its target. A create, split,
// or switch step that finds the target not green after this limit records
// the replacement as failed. The failure path then restores source writes,
// deletes the target, and resumes claims.
const SearchReplacementPauseLimit = 10 * time.Minute

// SearchWriteCompletionHorizon is the time from abandonment until a claim
// may resend a page that remains absent from its recorded index.
const SearchWriteCompletionHorizon = 90 * time.Second

// SearchWorkerSettings contains bounded environment-backed indexing
// settings.
type SearchWorkerSettings struct {
	PageBytes        int           `env:"OPENSEARCH_PAGE_BYTES"               envDefault:"4096"`
	MaxPages         int           `env:"OPENSEARCH_WORKER_MAX_PAGES"         envDefault:"32"`
	MaxBytes         int           `env:"OPENSEARCH_WORKER_MAX_BYTES"         envDefault:"5242880"`
	SliceBudget      time.Duration `env:"OPENSEARCH_WORKER_SLICE_BUDGET"      envDefault:"2s"`
	OperationTimeout time.Duration `env:"OPENSEARCH_WORKER_OPERATION_TIMEOUT" envDefault:"10s"`
	Lease            time.Duration `env:"OPENSEARCH_WORKER_LEASE"             envDefault:"30s"`
	IdleInterval     time.Duration `env:"OPENSEARCH_WORKER_IDLE_INTERVAL"     envDefault:"250ms"`
	Concurrency      int           `env:"OPENSEARCH_WORKER_CONCURRENCY"       envDefault:"1"`
	// ClassWeights sets each class's share of one worker's time while
	// several classes have pending work. It requires a weight of at least
	// one for every scheduled class and no other class.
	ClassWeights map[string]int `env:"OPENSEARCH_WORK_CLASS_WEIGHTS" envKeyValSeparator:":"`
	// ReplacementPauseLimit is the longest wait for a green replacement
	// target. It has no environment variable. LoadSearchWorkerSettings sets
	// it to SearchReplacementPauseLimit, and tests set a shorter limit.
	ReplacementPauseLimit time.Duration
	// WriteCompletionHorizon limits how long claims wait for an abandoned
	// write when its page remains absent. It does not have an environment
	// variable. LoadSearchWorkerSettings sets it to
	// SearchWriteCompletionHorizon, and tests set other horizons.
	WriteCompletionHorizon time.Duration
}

// LoadSearchWorkerSettings parses and validates the indexing worker
// environment.
//
// The settings include the number of concurrent workers.
//
//	"OPENSEARCH_WORKER_CONCURRENCY=1"
func LoadSearchWorkerSettings(ctx context.Context) (SearchWorkerSettings, error) {
	var settings SearchWorkerSettings
	if err := env.Parse(&settings); err != nil {
		wrapped := fmt.Errorf("parse search worker settings: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.worker.config_failed",
			slog.String("err", wrapped.Error()),
		)

		return SearchWorkerSettings{}, wrapped
	}

	if settings.ClassWeights == nil {
		const liveWeight = 4
		const secondaryWeight = 2
		settings.ClassWeights = map[string]int{
			"live":    liveWeight,
			"access":  secondaryWeight,
			"cleanup": secondaryWeight,
			"rescan":  1,
			"rollout": 1,
			"rebuild": 1,
			"copy":    secondaryWeight,
		}
	}

	settings.ReplacementPauseLimit = SearchReplacementPauseLimit
	settings.WriteCompletionHorizon = SearchWriteCompletionHorizon
	if err := settings.Validate(); err != nil {
		wrapped := fmt.Errorf("validate search worker settings: %w", err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.worker.config_failed",
			slog.String("err", wrapped.Error()),
		)

		return SearchWorkerSettings{}, wrapped
	}

	return settings, nil
}

// Validate enforces the production page, slice, lease, and class limits.
//
// A zero page budget fails validation.
//
//	SearchWorkerSettings{PageBytes: 0}
func (s SearchWorkerSettings) Validate() error {
	if s.PageBytes < searchPageByteMinimum || s.PageBytes > searchPageByteMaximum {
		return validationError(
			fmt.Sprintf(
				"search page bytes must be between %d and %d",
				searchPageByteMinimum,
				searchPageByteMaximum,
			),
		)
	}

	if s.MaxPages <= 0 || s.MaxPages > searchWorkerPageMaximum {
		return validationError(
			fmt.Sprintf("search worker pages must be between 1 and %d", searchWorkerPageMaximum),
		)
	}

	if s.MaxBytes <= 0 || s.MaxBytes > searchWorkerByteMaximum {
		return validationError(
			fmt.Sprintf("search worker bytes must be between 1 and %d", searchWorkerByteMaximum),
		)
	}

	if s.SliceBudget <= 0 || s.SliceBudget > 2*time.Second {
		return errSearchWorkerSliceBudgetMustBePositiveAndMust
	}

	if s.OperationTimeout <= 0 || s.OperationTimeout > 10*time.Second {
		return errSearchWorkerOperationTimeoutMustBePositiveAnd
	}

	if s.Lease <= s.SliceBudget+s.OperationTimeout {
		return errSearchWorkerLeaseMustExceedTheSliceBudgetPlus
	}

	if s.ReplacementPauseLimit <= s.Lease {
		return errSearchReplacementPauseLimitMustExceedTheWorker
	}

	if s.WriteCompletionHorizon <= s.OperationTimeout ||
		s.WriteCompletionHorizon >= s.ReplacementPauseLimit {
		return errSearchWriteCompletionHorizonMustExceedTheOperation
	}

	if s.IdleInterval <= 0 || s.Concurrency <= 0 || s.Concurrency > searchWorkerMaximum {
		return validationError(
			fmt.Sprintf(
				"search worker idle interval must be positive, "+
					"and concurrency must be between 1 and %d",
				searchWorkerMaximum,
			),
		)
	}

	return validateClassWeights(s.ClassWeights)
}
