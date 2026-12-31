package datagen

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	opensearch "github.com/opensearch-project/opensearch-go/v5"
	"github.com/opensearch-project/opensearch-go/v5/opensearchapi"
	search "goodkind.io/tack/adapters/opensearch"
	"goodkind.io/tack/core/clock"
)

// start records the first sample, then records one sample at each interval until finish stops
// sampling.
func (p *searchLoadPointsInTime) start(ctx context.Context) {
	p.started = clock.Now()
	p.record(ctx)
	go func() {
		defer close(p.done)
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.ErrorContext(
					ctx,
					"qa.datagen.search_load_point_in_time_panicked",
					slog.String("err", fmt.Sprint(recovered)),
				)
			}
		}()
		ticker := time.NewTicker(searchLoadPointInTimeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-ticker.C:
				p.record(ctx)
			}
		}
	}()
}

// finish stops interval sampling, records the last sample, and returns the report.
func (p *searchLoadPointsInTime) finish(ctx context.Context) SearchLoadPointInTime {
	close(p.stop)
	<-p.done
	p.record(ctx)
	p.mutex.Lock()
	defer p.mutex.Unlock()
	report := SearchLoadPointInTime{Peak: 0, Answered: 0, Samples: slices.Clone(p.samples)}
	for _, sample := range p.samples {
		if sample.Unavailable {
			continue
		}
		report.Answered++
		report.Peak = max(report.Peak, sample.Open)
	}
	return report
}

func (p *searchLoadPointsInTime) close(ctx context.Context) {
	if err := p.client.Close(); err != nil {
		slog.ErrorContext(
			ctx,
			"qa.datagen.search_load_point_in_time_close_failed",
			slog.String("err", err.Error()),
		)
	}
}

// record reads one sample and logs the first unavailable sample of the run at Error level.
func (p *searchLoadPointsInTime) record(ctx context.Context) {
	sample := p.read(ctx)
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if sample.Unavailable && !p.logged {
		p.logged = true
		slog.ErrorContext(
			ctx,
			"qa.datagen.search_load_point_in_time_unavailable",
			slog.String("err", sample.Error),
			slog.Int("status", sample.Status),
		)
	}
	p.samples = append(p.samples, sample)
}

func (p *searchLoadPointsInTime) read(ctx context.Context) SearchLoadPointInTimeSample {
	sample := SearchLoadPointInTimeSample{
		Offset:      clock.Now().Sub(p.started),
		Index:       "",
		Open:        0,
		Unavailable: false,
		Status:      0,
		Error:       "",
	}
	var stats searchLoadIndexStats
	request := &opensearchapi.IndicesStatsReq{
		Indices: []string{search.PublicAlias},
		Metric:  searchLoadIndexMetrics,
	}
	response, err := opensearch.Execute(ctx, p.client, http.MethodGet, request, &stats)
	if response != nil {
		sample.Status = response.StatusCode
	}
	switch {
	case err != nil:
		sample.Error = err.Error()
	case response.IsError():
		_ = response.Body.Close()
		sample.Error = fmt.Sprintf(
			"index statistics request failed with HTTP status %d for alias %s",
			response.StatusCode,
			search.PublicAlias,
		)
	case len(stats.Indices) != 1:
		sample.Error = fmt.Sprintf(
			"alias %s selects %d indices instead of one",
			search.PublicAlias,
			len(stats.Indices),
		)
	default:
		for index, stat := range stats.Indices {
			sample.Index, sample.Open = index, stat.Total.Search.PointInTimeCurrent
		}
		return sample
	}
	sample.Unavailable = true
	return sample
}
