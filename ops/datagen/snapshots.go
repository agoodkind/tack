package datagen

import (
	"context"
	"sync"
	"time"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/core/config"
)

// searchLoadPointInTimeInterval sets the time between point-in-time samples during a run.
const searchLoadPointInTimeInterval = 5 * time.Second

// searchLoadIndexMetrics restricts each index statistics request to the search metric group.
var searchLoadIndexMetrics = []string{"search"}

// SearchLoadPointInTime reports samples of open point-in-time contexts across all shard copies
// of the index that the node-pages alias selects. Each sample reads point_in_time_current from
// the total section of the search statistics. Tack opens one point in time per search session.
type SearchLoadPointInTime struct {
	// Peak is the largest open context count among successful index statistics reads.
	Peak int
	// Answered counts successful index statistics reads.
	Answered int
	Samples  []SearchLoadPointInTimeSample
}

// SearchLoadPointInTimeSample records one index statistics read. Unavailable is true when the
// request fails, OpenSearch returns an HTTP error status, or the alias does not select exactly
// one index. Status records the HTTP response status, or zero when the request did not receive
// a response.
type SearchLoadPointInTimeSample struct {
	Offset      time.Duration
	Index       string
	Open        int
	Unavailable bool
	Status      int
	Error       string
}

type searchLoadIndexStats struct {
	Indices map[string]searchLoadIndexStat `json:"indices"`
}

type searchLoadIndexStat struct {
	Total searchLoadIndexTotals `json:"total"`
}

type searchLoadIndexTotals struct {
	Search searchLoadSearchStat `json:"search"`
}

type searchLoadSearchStat struct {
	PointInTimeCurrent int `json:"point_in_time_current"`
}

// searchLoadPointsInTime reads index statistics with the runtime OpenSearch credential.
type searchLoadPointsInTime struct {
	client  *opensearch.Client
	stop    chan struct{}
	done    chan struct{}
	started time.Time                     `exhaustruct:"optional"`
	mutex   sync.Mutex                    `exhaustruct:"optional"`
	samples []SearchLoadPointInTimeSample `exhaustruct:"optional"`
	logged  bool                          `exhaustruct:"optional"`
}

func newSearchLoadPointsInTime(ctx context.Context, cfg *config.Config) (
	*searchLoadPointsInTime,
	error,
) {
	client, err := newSearchStatisticsClient(ctx, cfg, "qa datagen search-load")
	if err != nil {
		return nil, err
	}
	return &searchLoadPointsInTime{
		client: client,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}, nil
}

// newSearchStatisticsClient creates an OpenSearch client with the configured search endpoint,
// CA certificate, runtime username and password, request timeout, and retry count. Each error
// message starts with the command name that the caller passes.
func newSearchStatisticsClient(ctx context.Context, cfg *config.Config, command string) (
	*opensearch.Client,
	error,
) {
	certificate, err := config.LoadSearchCA(ctx, cfg.SearchCA)
	if err != nil {
		return nil, loggedError(
			ctx,
			command+": the command could not load the search CA certificate",
			err,
		)
	}
	settings := search.Config{
		Endpoint:       cfg.SearchEndpoint,
		CA:             certificate,
		Username:       cfg.SearchUsername,
		Password:       cfg.SearchPassword,
		RequestTimeout: cfg.SearchRequestTimeout,
		MaxRetries:     cfg.SearchMaxRetries,
	}
	if err := settings.Validate(ctx); err != nil {
		return nil, loggedError(
			ctx,
			command+": the command could not validate the search settings",
			err,
		)
	}
	client, err := opensearch.NewClient(settings.ClientConfig(nil))
	if err != nil {
		return nil, loggedError(
			ctx,
			command+": the command could not create an OpenSearch client",
			err,
		)
	}
	return client, nil
}
