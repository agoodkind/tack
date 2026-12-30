package telemetry

import (
	"expvar"
	"strconv"
)

// expvarInt64 is a settable [expvar.Var] holding one int64. [expvar.Int]
// does the same job but only exposes Add and Set(int64) on the concrete
// type; the small struct keeps the gauge map's value type explicit.
type expvarInt64 struct{ value int64 }

func (g *expvarInt64) String() string { return strconv.FormatInt(g.value, 10) }

// observeHistogram records one sample into the bucket+stats map pair.
// Callers pass the same buckets layout every time; the keys "le_<bound>"
// and "le_+Inf" are stable across calls so an external scraper can read
// them as a Prometheus-compatible histogram.
func observeHistogram(buckets, stats *expvar.Map, sample float64, bounds []float64) {
	for _, b := range bounds {
		if sample <= b {
			buckets.Add(histogramBucketKey(b), 1)
		}
	}

	buckets.Add("le_+Inf", 1)
	stats.Add("count", 1)
	addFloat(stats, "sum", sample)
}

// histogramBucketKey formats one upper bound as a stable expvar map key.
// Floats are rendered with the shortest representation that round-trips so
// keys do not flap between runs.
func histogramBucketKey(bound float64) string {
	return "le_" + strconv.FormatFloat(bound, 'f', -1, 64)
}

// addFloat increments a float-valued counter inside an [expvar.Map]. expvar
// only exposes integer Add; this helper finds-or-creates an [expvar.Float]
// under the key and bumps it.
func addFloat(m *expvar.Map, key string, delta float64) {
	v := m.Get(key)
	gauge, ok := v.(*expvar.Float)
	if !ok {
		gauge = new(expvar.Float)
		m.Set(key, gauge)
	}

	gauge.Add(delta)
}
