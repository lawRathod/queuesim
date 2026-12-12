package experiment

// WarmupMean is a running mean that ignores observations before a warm-up
// time. Use it in the model's per-tick hook so the model, which alone sees
// simulated timestamps, deletes its own transient:
//
//	wm := &experiment.WarmupMean{WarmupMs: 10_000}
//	b.AddHook(func(now core.SimTime) {
//		wm.Observe(now.Int64(), float64(processor.InputLen()))
//	})
//	// after Run:
//	metrics["mean_queue_len"] = wm.Mean()
//
// Observations at exactly WarmupMs are retained; a zero or negative warm-up
// retains everything. The zero value is ready to use. WarmupMean is not safe
// for concurrent use; each replication owns its own instance.
type WarmupMean struct {
	// WarmupMs is the first simulated millisecond whose observation counts.
	WarmupMs int64
	n        int64
	sum      float64
}

// Observe records value sampled at simulated time atMs, ignoring samples
// taken before the warm-up horizon.
func (w *WarmupMean) Observe(atMs int64, value float64) {
	if atMs < w.WarmupMs {
		return
	}
	w.n++
	w.sum += value
}

// Mean returns the mean of the retained observations, or 0 when none were
// retained.
func (w *WarmupMean) Mean() float64 {
	if w.n == 0 {
		return 0
	}
	return w.sum / float64(w.n)
}

// N returns the number of retained observations.
func (w *WarmupMean) N() int64 { return w.n }
