package datagen

import (
	"context"
	"fmt"
	"sync"
	"time"

	"goodkind.io/tack/core/clock"
)

func (m *searchMixed) runLoads(scheduleContext, callContext context.Context) SearchLoadSummary {
	results := make([]SearchLoadSummary, len(m.loads))
	planned := 0
	var loads sync.WaitGroup
	for index, load := range m.loads {
		loadPlanned := int(load.options.Duration * time.Duration(load.options.Rate) / time.Minute)
		planned += loadPlanned
		loads.Go(func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					m.recordPanic(
						callContext,
						"qa.datagen.search_mixed_load_panicked",
						fmt.Sprint(recovered),
					)
				}
			}()
			results[index] = load.run(scheduleContext, callContext, loadPlanned)
		})
	}
	loads.Wait()
	sent, dropped, distinct, elapsed := 0, 0, 0, time.Duration(0)
	for _, result := range results {
		sent, dropped, distinct = sent+result.Sent, dropped+result.Dropped, distinct+result.DistinctQueries
		elapsed = max(elapsed, result.Elapsed)
	}
	return m.loadStats.summary(false, planned, sent, dropped, distinct, elapsed)
}

func (m *searchMixed) write(scheduleContext, callContext context.Context, planned int) time.Duration {
	interval := time.Minute / time.Duration(m.options.WriteRate)
	slots := searchMixedChangeSlots(planned, m.options.MetadataWrites, m.options.Moves)
	due := make([]searchMixedChangeKind, 0, len(slots))
	started := clock.Now()
	for index := range planned {
		if !waitForSearchLoadStart(scheduleContext, started.Add(time.Duration(index)*interval)) {
			break
		}
		if kind, found := slots[index]; found {
			due = append(due, kind)
		}
		if len(due) > 0 && m.writeChange(callContext, due[0]) {
			due = due[1:]
			continue
		}
		m.writeOne(callContext, index)
	}
	return clock.Now().Sub(started)
}

func (m *searchMixed) writeOne(callContext context.Context, index int) {
	switch index % searchMixedWriteKinds {
	case searchMixedEditKind:
		if node := m.settledNode(true); node != nil {
			m.editIssue(callContext, index, node)
			return
		}
	case searchMixedDeleteKind:
		if node := m.settledNode(false); node != nil {
			m.deleteIssue(callContext, index, node)
			return
		}
	}
	m.createScheduledIssue(callContext, index)
}
