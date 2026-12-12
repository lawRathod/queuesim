package tasqueue

import "github.com/lawRathod/queuesim/model/monitor"

// attachLabeledMetrics registers the OPT-IN labeled/attributed surfaces for
// the tasqueue queue: the broker queue and the dispatch buffer that the
// unlabeled tasqueue.queue.depth gauge sums. Off by default; the closures are
// pure reads (zero RNG draws, zero mutation).
func (rt *runtime) attachLabeledMetrics(m *monitor.Monitor) {
	depth := monitor.LoadName("tasqueue", monitor.LoadQueueDepth)
	broker := []monitor.Label{{Key: "queue", Value: "tasks"}, {Key: "surface", Value: "broker"}}
	dispatch := []monitor.Label{{Key: "queue", Value: "tasks"}, {Key: "surface", Value: "dispatch"}}
	m.AddGaugeKey(depth, broker, func() int64 { return int64(rt.q.Len()) })
	m.AddGaugeKey(depth, dispatch, func() int64 { return int64(len(rt.dispatch)) })
}
