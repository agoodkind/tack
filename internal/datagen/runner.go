package datagen

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"goodkind.io/tack/core/clock"
)

const (
	searchMixedPollInterval = 250 * time.Millisecond
	searchMixedWriteKinds   = 3
	searchMixedEditKind     = 1
	searchMixedDeleteKind   = 2
)

var (
	errSearchMixedPhasePanic = errors.New("qa datagen search-mixed: workload phase panicked")
	errSearchMixedPanic      = errors.New("qa datagen search-mixed: a workload goroutine panicked")
)

// run starts sampling, searches, workload phases, and scheduled writes.
// After the searches, phases, and writes finish, it waits for search work to finish
// unless its schedule context has ended. Freshness probes search for markers during this wait.
// It then waits until all probe checks settle, the next pass that starts after drain starts
// finishes, or its schedule context ends. drain then cancels probing and waits for the prober.
// If a workload phase returns an error or panics, run cancels its schedule context.
// The cancellation stops search loads and scheduled writes.
// run skips the catch-up wait, and drain ends its probe wait at the next poll.
// run calls drain to cancel the probe context and wait for the prober, then closes stopSampler and waits for the sampler, then returns the summary and the joined phase and panic errors.
func (m *searchMixed) run(parentSchedule, callContext context.Context, plannedWrites int) (
	SearchMixedSummary,
	error,
) {
	scheduleContext, stopSchedule := context.WithCancel(parentSchedule)
	defer stopSchedule()
	probeContext, stopProbes := context.WithCancel(callContext)
	defer stopProbes()
	proberDone := make(chan struct{})
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				m.recordPanic(
					callContext,
					"qa.datagen.search_mixed_probe_panicked",
					fmt.Sprint(recovered),
				)
			}
		}()
		m.probe(probeContext, proberDone)
	}()
	windowStarted := clock.Now()
	stopSampler, samplerDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				m.recordPanic(
					callContext,
					"qa.datagen.search_mixed_sampler_panicked",
					fmt.Sprint(recovered),
				)
			}
		}()
		m.sampleUntil(callContext, windowStarted, stopSampler, samplerDone)
	}()
	searches := make(chan SearchLoadSummary, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				m.recordPanic(
					callContext,
					"qa.datagen.search_mixed_load_panicked",
					fmt.Sprint(recovered),
				)
				searches <- m.loadStats.summary(false, 0, 0, 0, 0, 0)
			}
		}()
		searches <- m.runLoads(scheduleContext, callContext)
	}()
	phaseErrors := make(chan error, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.ErrorContext(
					callContext,
					"qa.datagen.search_mixed_phase_panicked",
					slog.String("err", fmt.Sprint(recovered)),
				)
				stopSchedule()
				phaseErrors <- errSearchMixedPhasePanic
			}
		}()
		phaseErr := m.runPhases(scheduleContext, callContext, windowStarted)
		if phaseErr != nil {
			stopSchedule()
		}
		phaseErrors <- phaseErr
	}()
	writeElapsed := m.write(scheduleContext, callContext, plannedWrites)
	searchSummary := <-searches
	phaseErr := <-phaseErrors
	writesEnded := clock.Now()
	if scheduleContext.Err() == nil {
		m.catchUp(scheduleContext, writesEnded)
	}
	m.drain(scheduleContext, stopProbes, proberDone)
	close(stopSampler)
	<-samplerDone
	summary := m.stats.summary(searchSummary, plannedWrites, writeElapsed)
	summary.Endpoints, summary.Tenants, summary.Measured = len(
		m.options.Endpoints,
	), len(m.tenants), true
	summary.Changes.MetadataPlanned, summary.Changes.MovesPlanned = m.options.MetadataWrites, m.options.Moves
	summary.Stopped = parentSchedule.Err() != nil
	m.phases.apply(&summary)
	return summary, errors.Join(phaseErr, m.panicError())
}

// recordPanic logs a recovered panic and records an error for run to return.
func (m *searchMixed) recordPanic(ctx context.Context, event, detail string) {
	slog.ErrorContext(ctx, event, slog.String("err", detail))
	m.failureMutex.Lock()
	defer m.failureMutex.Unlock()
	m.failures = append(m.failures, fmt.Errorf("%w: %s", errSearchMixedPanic, detail))
}

func (m *searchMixed) panicError() error {
	m.failureMutex.Lock()
	defer m.failureMutex.Unlock()
	if len(m.failures) == 0 {
		return nil
	}
	joined := errors.Join(m.failures...)
	slog.Error("qa.datagen.search_mixed_panics_recorded", slog.String("err", joined.Error()))
	return joined
}
