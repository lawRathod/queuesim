// Package simulate runs a spec through the queue-network simulator. It compiles
// a *spec.Resolved into model nodes, runs independent replications, and
// reports each measure as the replication mean with a t-based confidence
// interval.
//
// The simulator serves FCFS only, so Check refuses PS, LCFS-PR and priority
// scheduling. It also refuses station routing the model cannot express: a
// processor routes per station, so classes sharing a station must have the
// same routing row, or each must have a single deterministic destination or
// exit. Finite capacities drop blocked tasks, which would remove customers
// from a closed population, so Check refuses a capacity that can drop tasks
// from a closed class.
//
// Times are simulated in whole milliseconds. A spec in seconds is multiplied
// by 1000 before it reaches the model, and every reported time and rate is
// converted back to the spec's unit. Service means below the 10 ms clock are
// reported in Result.Notes.
//
// Measures follow analytic's order and naming: per station utilization, then
// per served class throughput, queue_len and response_time, then station
// blocking, then network response_time and throughput per class.
//
// Delay stations (servers 0) run with a Budget, not an unbounded in-flight
// count: the sum of the populations of the closed classes that visit the
// station, plus one million (openDelayBudget) when any open class visits. The
// open budget is deliberately large enough that a delay station is
// effectively unbounded at realistic loads; a run that exceeds it queues the
// excess instead of starting it immediately, so the budget is documented
// rather than silently unlimited.
package simulate

import (
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/spec"
)

// Backend runs a Resolved spec through the simulator.
type Backend struct{}

var _ spec.Backend = Backend{}

// Name identifies the backend.
func (Backend) Name() string { return "simulate" }

const (
	defaultReplications = 30
	defaultConfidence   = 0.95
	defaultCompletions  = 20_000
	// maxDefaultHorizonMs caps the default horizon: the simulator steps
	// every millisecond, so a slow model would otherwise take minutes.
	maxDefaultHorizonMs = 1_000_000
	openDelayBudget     = 1_000_000
	clockFloorMs        = 10
)

// Check refuses disciplines the simulator does not serve, finite capacities
// that would drop tasks from a closed class, and routing rows the model cannot
// express per station.
func (b Backend) Check(r *spec.Resolved) []spec.Refusal {
	var out []spec.Refusal
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Discipline != spec.FCFS {
			out = append(out, spec.Refusal{
				Element: "station " + st.Name,
				Reason:  "the simulator serves FCFS only, not " + st.Discipline,
			})
		}
		if st.Capacity > 0 {
			closedPop, closedName := 0, ""
			openVisits := false
			for c := range r.Classes {
				if r.Classes[c].Visits[s] <= 0 {
					continue
				}
				if r.Classes[c].Open {
					openVisits = true
					continue
				}
				closedPop += r.Classes[c].Population
				if closedName == "" {
					closedName = r.Classes[c].Name
				}
			}
			if closedPop > 0 && (openVisits || st.Capacity < closedPop) {
				out = append(out, spec.Refusal{
					Element: "station " + st.Name,
					Reason:  "a finite capacity can drop tasks from closed class " + closedName + "; the simulator cannot block and retry a closed population",
				})
			}
		}
		if _, reason := planRoute(r, s); reason != "" {
			out = append(out, spec.Refusal{Element: "station " + st.Name, Reason: reason})
		}
	}
	return out
}

// Solve runs the replications and summarizes each measure. Replications 0
// means 30 and Confidence 0 means 0.95. Horizon 0 picks a run long enough for
// about 20,000 completions at the reference point, capped at 1,000,000 ms with
// a note, and Warmup 0 discards the first tenth of the horizon.
func (b Backend) Solve(r *spec.Resolved, opt spec.Options) (*spec.Result, error) {
	if refs := b.Check(r); len(refs) > 0 {
		return nil, refuseError(refs)
	}
	cfg, err := makeRunConfig(r, opt)
	if err != nil {
		return nil, err
	}
	descs := measureDescs(r)
	exp, err := experiment.Run(experiment.Config{
		RootSeed:     opt.Seed,
		Replications: cfg.replications,
		Parallel:     runtime.GOMAXPROCS(0),
		Confidence:   cfg.confidence,
	}, func(seed int64) (map[string]float64, error) {
		return runReplication(r, cfg, descs, seed)
	})
	if err != nil {
		return nil, fmt.Errorf("simulate: %w", err)
	}

	summaries := make(map[string]experiment.MetricSummary, len(exp.Metrics))
	for _, m := range exp.Metrics {
		summaries[m.Name] = m
	}
	res := &spec.Result{Backend: b.Name(), Kind: spec.Estimate}
	for i, d := range descs {
		m, ok := summaries[metricKey(i)]
		if !ok {
			return nil, fmt.Errorf("simulate: missing summary for %s %s/%s", d.name, d.station, d.class)
		}
		res.Measures = append(res.Measures, spec.Measure{
			Station: d.station,
			Class:   d.class,
			Name:    d.name,
			Value:   m.Mean,
			Lo:      m.CILow,
			Hi:      m.CIHigh,
		})
	}
	res.Notes = lowServiceNotes(r, cfg.scale)
	if cfg.cappedFrom > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf(
			"default horizon capped at %d ms, about %.0f completions at the reference point instead of %d; set Horizon for tighter intervals",
			maxDefaultHorizonMs, defaultCompletions*float64(maxDefaultHorizonMs)/float64(cfg.cappedFrom), defaultCompletions))
	}
	return res, nil
}

func refuseError(refs []spec.Refusal) error {
	var b strings.Builder
	b.WriteString("simulate: refuses ")
	for i, ref := range refs {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(ref.Element)
		b.WriteString(": ")
		b.WriteString(ref.Reason)
	}
	return fmt.Errorf("%s", b.String())
}

// runOptions is the resolved run configuration. scale converts the spec's
// time unit to simulated milliseconds.
type runOptions struct {
	replications int
	confidence   float64
	scale        float64
	horizonMs    int64
	// cappedFrom is the default horizon in ms before maxDefaultHorizonMs
	// cut it, or 0 when it was not cut.
	cappedFrom int64
	warmupMs   int64
}

func makeRunConfig(r *spec.Resolved, opt spec.Options) (runOptions, error) {
	cfg := runOptions{replications: opt.Replications, confidence: opt.Confidence, scale: 1}
	if cfg.replications == 0 {
		cfg.replications = defaultReplications
	}
	if cfg.replications < 0 {
		return runOptions{}, fmt.Errorf("simulate: Replications must be >= 0, got %d", opt.Replications)
	}
	if cfg.confidence == 0 {
		cfg.confidence = defaultConfidence
	}
	if !(cfg.confidence > 0 && cfg.confidence < 1) {
		return runOptions{}, fmt.Errorf("simulate: Confidence must be in (0,1), got %v", opt.Confidence)
	}
	if r.TimeUnit == "s" {
		cfg.scale = 1000
	}

	horizon := opt.Horizon
	if horizon == 0 {
		horizon = defaultHorizon(r)
	}
	if err := checkFinitePositive("Horizon", horizon); err != nil {
		return runOptions{}, err
	}
	horizonMs, err := toMs(horizon, cfg.scale)
	if err != nil {
		return runOptions{}, fmt.Errorf("simulate: Horizon %v: %w", horizon, err)
	}
	if opt.Horizon == 0 && horizonMs > maxDefaultHorizonMs {
		cfg.cappedFrom = horizonMs
		horizonMs = maxDefaultHorizonMs
	}
	warmup := opt.Warmup
	if warmup == 0 {
		cfg.warmupMs = horizonMs / 10
	} else {
		if math.IsNaN(warmup) || math.IsInf(warmup, 0) || warmup < 0 {
			return runOptions{}, fmt.Errorf("simulate: Warmup must be finite and >= 0, got %v", opt.Warmup)
		}
		warmupMs, err := toMs(warmup, cfg.scale)
		if err != nil {
			return runOptions{}, fmt.Errorf("simulate: Warmup %v: %w", warmup, err)
		}
		cfg.warmupMs = warmupMs
	}
	if cfg.warmupMs >= horizonMs {
		return runOptions{}, fmt.Errorf("simulate: Warmup %d ms must be below Horizon %d ms", cfg.warmupMs, horizonMs)
	}
	cfg.horizonMs = horizonMs
	return cfg, nil
}

func checkFinitePositive(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fmt.Errorf("simulate: %s must be finite and > 0, got %v", name, v)
	}
	return nil
}

func toMs(v, scale float64) (int64, error) {
	ms := v * scale
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms >= float64(math.MaxInt64) {
		return 0, fmt.Errorf("%v is outside the simulated time range", ms)
	}
	rounded := int64(math.Round(ms))
	if rounded < 1 {
		return 0, fmt.Errorf("%v is below one simulated millisecond", ms)
	}
	return rounded, nil
}

// defaultHorizon returns a horizon in the spec's time unit that yields about
// defaultCompletions across the reference points: the open arrival rate, plus
// each closed class's lower-bound throughput N/(N*D+Z).
func defaultHorizon(r *spec.Resolved) float64 {
	var rate float64
	for c := range r.Classes {
		class := &r.Classes[c]
		if class.Open {
			rate += class.Lambda
			continue
		}
		n := float64(class.Population)
		var d, z float64
		for s := range r.Stations {
			if r.Stations[s].Servers == 0 {
				z += r.Demand(c, s)
				continue
			}
			d += r.Demand(c, s)
		}
		if denom := n*d + z; denom > 0 {
			rate += n / denom
		}
	}
	if rate <= 0 {
		return 1
	}
	return defaultCompletions / rate
}

// measureDesc is one output measure and where its replication value lives.
type measureDesc struct {
	station, class string
	name           string
	stationIdx     int
	classIdx       int
}

// measureDescs lists measures in the same order and naming as analytic: per
// station utilization, then per served class throughput, queue_len and
// response_time, then station blocking, then network response_time and
// throughput per class.
func measureDescs(r *spec.Resolved) []measureDesc {
	var out []measureDesc
	for s := range r.Stations {
		st := &r.Stations[s]
		if st.Servers > 0 {
			out = append(out, measureDesc{station: st.Name, name: spec.Utilization, stationIdx: s, classIdx: -1})
		}
		for c := range r.Classes {
			if r.Classes[c].Visits[s] <= 0 {
				continue
			}
			out = append(out,
				measureDesc{station: st.Name, class: r.Classes[c].Name, name: spec.Throughput, stationIdx: s, classIdx: c},
				measureDesc{station: st.Name, class: r.Classes[c].Name, name: spec.QueueLen, stationIdx: s, classIdx: c},
				measureDesc{station: st.Name, class: r.Classes[c].Name, name: spec.ResponseTime, stationIdx: s, classIdx: c},
			)
		}
		if st.Capacity > 0 {
			out = append(out, measureDesc{station: st.Name, name: spec.Blocking, stationIdx: s, classIdx: -1})
		}
	}
	for c := range r.Classes {
		out = append(out,
			measureDesc{class: r.Classes[c].Name, name: spec.ResponseTime, stationIdx: -1, classIdx: c},
			measureDesc{class: r.Classes[c].Name, name: spec.Throughput, stationIdx: -1, classIdx: c},
		)
	}
	return out
}

func metricKey(i int) string { return "m" + strconv.Itoa(i) }

// lowServiceNotes reports service means below the simulator's millisecond
// clock. A single note lists every affected station/class pair in spec order.
func lowServiceNotes(r *spec.Resolved, scale float64) []string {
	var low []string
	for s := range r.Stations {
		st := &r.Stations[s]
		for c := range r.Classes {
			if st.Service[c] == nil || r.Classes[c].Visits[s] <= 0 {
				continue
			}
			meanMs := st.Service[c].Mean * scale
			if meanMs < clockFloorMs {
				low = append(low, fmt.Sprintf("%s/%s %.6g ms", st.Name, r.Classes[c].Name, meanMs))
			}
		}
	}
	if len(low) == 0 {
		return nil
	}
	return []string{"service mean below the simulator's 10 ms clock: " + strings.Join(low, ", ")}
}
