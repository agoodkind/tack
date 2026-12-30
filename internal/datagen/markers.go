package datagen

import (
	"context"
	"slices"

	"goodkind.io/tack/core/clock"
)

// probeMarkers searches each pending marker with a separate public tack_search query under
// the marker's tenant, one search at a time. The "and" lexical operator scores a page only
// when the page contains every query term.
// When the first result page contains the issue's node ID, probeMarkers records the freshness
// lag and removes the marker. When afterCatchUp is true, it sets searchedAfterCatchUp for each
// remaining marker that it searched without an error.
func (m *searchMixed) probeMarkers(ctx context.Context, tick int, afterCatchUp bool) {
	m.probeMutex.Lock()
	pending := slices.Clone(m.markers)
	m.probeMutex.Unlock()
	found := make(map[*searchMixedNode]string)
	searched := make(map[*searchMixedNode]string)
	for _, entry := range pending {
		tenant := m.tenants[entry.node.tenant]
		driver := m.driver(tick + entry.node.ordinal)
		page, err := callSearch(
			ctx,
			driver,
			m.identities(entry.node.tenant, driver),
			tenant.token(),
			tenant.entry(),
			entry.marker,
			"",
		)
		if err != nil {
			m.stats.count(&m.stats.probeErrors)
			continue
		}
		searched[entry.node] = entry.marker
		if slices.Contains(page.IDs, entry.node.id) {
			m.stats.markerFound(clock.Now().Sub(entry.committed))
			m.settle(entry.node, entry.marker)
			found[entry.node] = entry.marker
		}
	}
	m.probeMutex.Lock()
	defer m.probeMutex.Unlock()
	m.markers = slices.DeleteFunc(
		m.markers,
		func(entry searchMixedMarker) bool { return found[entry.node] == entry.marker },
	)
	for index := range m.markers {
		entry := &m.markers[index]
		if afterCatchUp && searched[entry.node] == entry.marker {
			entry.searchedAfterCatchUp = true
		}
	}
}
