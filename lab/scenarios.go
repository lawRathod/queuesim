package lab

import "sort"

// Scenario is one runnable model: catalog text, a knob surface, and a run
// function. Built-in scenarios and researcher scenarios use this same type.
// Register it to make it available to the CLI and dashboard.
type Scenario struct {
	ID          string
	Model       string
	Group       string
	Title       string
	Subtitle    string
	Blurb       string
	WhatToWatch []string
	Knobs       []Knob
	Preset      map[string]float64
	DefaultSeed int64
	// Charts and Series describe the timeline. Run may leave them empty;
	// Execute stamps them onto the returned Run.
	Charts []Chart
	Series []SeriesMeta
	// Run builds and executes the model. vals contains every knob resolved
	// from defaults, preset, and user overrides, and seed is the effective
	// run seed with DSTSEED already applied.
	Run func(vals map[string]float64, seed int64) (*Run, error)
}

func (s *Scenario) info() Info {
	return Info{
		ID:          s.ID,
		Model:       s.Model,
		Group:       s.Group,
		Title:       s.Title,
		Subtitle:    s.Subtitle,
		Blurb:       s.Blurb,
		WhatToWatch: s.WhatToWatch,
		Knobs:       s.Knobs,
		Preset:      effectiveValues(s.Knobs, s.Preset, nil),
		DefaultSeed: s.DefaultSeed,
		Charts:      s.Charts,
		Series:      s.Series,
	}
}

func chartsFor(model string) []Chart {
	if model == "tasqueue" {
		return tasqueueCharts
	}
	return temporalCharts
}

func seriesFor(model string) []SeriesMeta {
	if model == "tasqueue" {
		return tasqueueSeries
	}
	return temporalSeries
}

// temporalScenarios are the curated Temporal experiments. Each one isolates
// a mechanism the model was built to expose.
var temporalScenarios = []*Scenario{
	{
		ID: "calm", Model: "temporal", Group: "Temporal", Title: "Calm seas",
		Subtitle: "A 50-workflow burst on a healthy cluster",
		Blurb: "The baseline: every workflow start is sync-matched to a parked poller, the activity runs once, " +
			"and nothing queues. Watch how little the backlog lines move — this is what healthy looks like.",
		WhatToWatch: []string{
			"Workflows complete in a single attempt (attempts per start ≈ 1.0).",
			"The matching backlog stays at zero — sync-match hands each task straight to a poller.",
			"Schedule-to-start latency is a few milliseconds.",
		},
		Knobs:       temporalKnobs,
		Preset:      map[string]float64{"burst_count": 50, "sim_end_ms": 10000},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "steady-load", Model: "temporal", Group: "Temporal", Title: "Steady load",
		Subtitle: "20 workflows per second, no failures",
		Blurb: "A sustained arrival stream. The system reaches a steady state where goodput equals the arrival rate. " +
			"Push the arrival rate or cut the poller count and watch the queues start to slope upward.",
		WhatToWatch: []string{
			"Throughput lines flatten at the arrival rate — the system is keeping up.",
			"The poller lines saw-tooth as workers park, take, and park again.",
			"Raise arrival rate above what the pollers can serve and the backlog begins to grow.",
		},
		Knobs:       temporalKnobs,
		Preset:      map[string]float64{"burst_count": 50, "arrival_rate": 20, "sim_end_ms": 20000},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "load-drop", Model: "temporal", Group: "Temporal", Title: "Load drop, slow recovery",
		Subtitle: "Arrivals fall from 40/s to 5/s while the backlog is still deep",
		Blurb: "A 40/s spike fills the activity queue; at 10 s the arrival rate falls to 5/s. The backlog turns " +
			"down immediately, but the oldest task's wait keeps climbing until the queue shortens — the tail " +
			"outlives the load. This is why 'the load is gone' is not the same as 'the system has recovered'.",
		WhatToWatch: []string{
			"The dashed marker at 10 s is the load step.",
			"Backlog depth falls from 10 s onward, but head age keeps rising for another ~10 s.",
			"Recovery is set by backlog depth ÷ spare drain rate, not by the arrival rate.",
		},
		Knobs: temporalKnobs,
		Preset: map[string]float64{
			"burst_count": 50, "arrival_rate": 40, "arrival_rate2": 5, "arrival_switch_ms": 10000,
			"pollers_act": 1, "activity_ms": 50, "sim_end_ms": 30000,
		},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "retry-storm", Model: "temporal", Group: "Temporal", Title: "Retry storm",
		Subtitle: "Half the workflows keep failing",
		Blurb: "50% of workflows are bad actors: every activity attempt fails and is retried. Retries re-enter the same " +
			"matching queue, so a modest failure rate turns into several times the load. Attempts per start is the headline.",
		WhatToWatch: []string{
			"Attempts per start climbs well above 1 — the retry amplification.",
			"The retries-per-second line roughly doubles the completed line.",
			"Failures only stop when the retry budget is exhausted (raise Max attempts).",
		},
		Knobs: temporalKnobs,
		Preset: map[string]float64{
			"burst_count": 50, "arrival_rate": 10, "sim_end_ms": 30000,
			"cascade_bad_fraction": 0.5, "fault_start_ms": 1, "fault_end_ms": 0,
			"retry_max_attempts": 5, "retry_initial_ms": 100,
		},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "outage", Model: "temporal", Group: "Temporal", Title: "Outage and recovery",
		Subtitle: "A 10-second failure window with exponential backoff",
		Blurb: "Every activity fails between 2 s and 12 s. Retries back off exponentially, so the system damps its own " +
			"retry load instead of hammering the queue. When the window closes the remaining retries succeed and the system recovers.",
		WhatToWatch: []string{
			"The shaded band is the fault window.",
			"During the band, retries dominate and completions stop.",
			"After the band, a burst of green completions drains the accumulated work.",
		},
		Knobs: temporalKnobs,
		Preset: map[string]float64{
			"burst_count": 50, "arrival_rate": 20, "sim_end_ms": 30000,
			"cascade_bad_fraction": 1, "fault_start_ms": 2000, "fault_end_ms": 12000,
			"retry_max_attempts": 10, "retry_initial_ms": 200, "retry_coeff": 1.5,
		},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "throttle", Model: "temporal", Group: "Temporal", Title: "Dispatch throttle",
		Subtitle: "Arrivals at 20/s, dispatch capped at 5/s",
		Blurb: "A token bucket limits how fast matching dispatches tasks. Arrivals are four times the service rate, so the " +
			"backlog grows without bound. This is the clearest view of a saturated queue and its head-of-line age.",
		WhatToWatch: []string{
			"Workflow backlog climbs in a straight line — arrivals minus the 5/s drain.",
			"Backlog head age grows with it: the oldest task waits longer and longer.",
			"Cut arrivals or raise the dispatch rate and the line bends back toward zero.",
		},
		Knobs: temporalKnobs,
		Preset: map[string]float64{
			"burst_count": 50, "arrival_rate": 20, "dispatch_rate": 5, "sim_end_ms": 20000,
		},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "fanout", Model: "temporal", Group: "Temporal", Title: "Fan-out",
		Subtitle: "Every workflow spawns four child activities",
		Blurb: "A workflow that fans out to K children multiplies activity adds by K. With K=4 the activity load is five " +
			"times the workflow load, even though the arrival rate never changed.",
		WhatToWatch: []string{
			"Activity adds per second settle at (K+1) × workflows started per second.",
			"The activity backlog is the first place congestion appears.",
			"Raise K and the multiplier follows.",
		},
		Knobs: temporalKnobs,
		Preset: map[string]float64{
			"burst_count": 50, "arrival_rate": 10, "fanout_k": 4, "sim_end_ms": 20000,
		},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
	{
		ID: "bottleneck", Model: "temporal", Group: "Temporal", Title: "Activity bottleneck",
		Subtitle: "One activity poller against 40 workflows per second",
		Blurb: "Each activity takes 50 ms and there is a single activity poller, so the activity queue can retire at most " +
			"20 tasks per second. Arrivals are double that: the activity backlog grows and schedule-to-start latency " +
			"climbs with it. The workflow queue stays empty because starts are cheap — the bottleneck is one layer down.",
		WhatToWatch: []string{
			"The activity backlog climbs while the workflow backlog stays flat.",
			"Completed throughput pins at the poller's service rate (~20/s), not the arrival rate.",
			"Schedule-to-start p99 reaches seconds. Add pollers and watch both lines collapse.",
		},
		Knobs: temporalKnobs,
		Preset: map[string]float64{
			"burst_count": 50, "arrival_rate": 40, "pollers_act": 1, "activity_ms": 50, "sim_end_ms": 20000,
		},
		DefaultSeed: 42,
		Run:         executeTemporal,
	},
}

// tasqueueScenarios exercise the simpler worker-pool Model: a broker, a
// polling fleet, retries, and the DAG combinators.
var tasqueueScenarios = []*Scenario{
	{
		ID: "tasq-hello", Model: "tasqueue", Group: "Tasqueue", Title: "Hello, job",
		Subtitle: "20 jobs, three workers, no failures",
		Blurb: "The smallest possible run: jobs land in the broker, three workers poll and execute them, everything " +
			"succeeds. This is the reference shape every other Tasqueue scenario deviates from.",
		WhatToWatch: []string{
			"The broker backlog spikes at t=0 and drains at the worker service rate.",
			"Three handlers run concurrently — the in-flight line tops out at 3.",
			"Every job completes once, with no retries.",
		},
		Knobs:       tasqueueKnobs,
		Preset:      map[string]float64{"burst_count": 20, "fail_p": 0, "service_ms": 5, "sim_end_ms": 3000},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
	{
		ID: "tasq-flaky", Model: "tasqueue", Group: "Tasqueue", Title: "Flaky handler",
		Subtitle: "40% of attempts fail, up to three retries",
		Blurb: "Each attempt has a 40% chance of failing. With three retries most jobs eventually succeed, but the " +
			"attempt counter shows the hidden cost: attempts per start rises to about 1.6.",
		WhatToWatch: []string{
			"Retried attempts appear as a second throughput line.",
			"Attempts per start is the retry amplification, not the failure rate.",
			"Set Max retries to 0 and watch the failure count jump: the first error becomes terminal.",
		},
		Knobs: tasqueueKnobs,
		Preset: map[string]float64{
			"burst_count": 20, "fail_p": 0.4, "max_retries": 3, "service_ms": 5, "sim_end_ms": 5000,
		},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
	{
		ID: "tasq-overload", Model: "tasqueue", Group: "Tasqueue", Title: "Worker overload",
		Subtitle: "100 jobs, two workers, 50 ms each",
		Blurb: "100 jobs arrive at once but two workers can only retire 40 jobs per second. The backlog is unbounded " +
			"unless a queue capacity or deadline is set — try lowering capacity and watch rejected adds appear.",
		WhatToWatch: []string{
			"The broker backlog drains at exactly the worker service rate.",
			"Lower the queue capacity to see admission rejects.",
			"Give the queue a deadline to see waiting jobs expire instead of completing.",
		},
		Knobs: tasqueueKnobs,
		Preset: map[string]float64{
			"burst_count": 100, "num_workers": 2, "service_ms": 50, "fail_p": 0, "sim_end_ms": 10000,
		},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
	{
		ID: "tasq-chain", Model: "tasqueue", Group: "Tasqueue", Title: "Job chain",
		Subtitle: "Four-step OnSuccess chains",
		Blurb: "Each job enqueues its successor on success, so one logical chain is four sequential handler attempts. " +
			"Chain steps done counts the links; a failure anywhere aborts the rest of the chain.",
		WhatToWatch: []string{
			"Chain steps accumulate in waves, one handler time apart.",
			"Set the chain length to 8 and the total run time doubles.",
			"Turn on failures: the first failed step ends its chain.",
		},
		Knobs: tasqueueKnobs,
		Preset: map[string]float64{
			"burst_count": 10, "chain_len": 4, "fail_p": 0, "service_ms": 5, "sim_end_ms": 5000,
		},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
	{
		ID: "tasq-group", Model: "tasqueue", Group: "Tasqueue", Title: "Job group",
		Subtitle: "Five-member groups that join only if all succeed",
		Blurb: "A group fans out into five jobs and joins when every member finishes. One failure fails the whole group, " +
			"so a 10% per-attempt failure rate is much worse for groups than for plain jobs.",
		WhatToWatch: []string{
			"Five attempts run concurrently per group.",
			"Group members done rises in fives; completed groups rise more slowly.",
			"Raise the failure probability and watch groups fail as units.",
		},
		Knobs: tasqueueKnobs,
		Preset: map[string]float64{
			"burst_count": 10, "group_size": 5, "fail_p": 0, "service_ms": 5, "sim_end_ms": 5000,
		},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
	{
		ID: "tasq-scheduled", Model: "tasqueue", Group: "Tasqueue", Title: "Scheduled arrivals",
		Subtitle: "A new burst every 500 ms",
		Blurb: "Instead of one burst, a scheduler enqueues five jobs twice a second. This is the periodic-workload shape: " +
			"the backlog returns to zero between ticks if the workers keep up.",
		WhatToWatch: []string{
			"The backlog saw-tooths instead of draining once.",
			"Throughput settles at the scheduler's average rate.",
			"Shorten the period below the service time and the saw-tooth turns into a growing backlog.",
		},
		Knobs: tasqueueKnobs,
		Preset: map[string]float64{
			"burst_count": 5, "schedule_every_ms": 500, "fail_p": 0, "service_ms": 5, "sim_end_ms": 8000,
		},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
	{
		ID: "tasq-poison", Model: "tasqueue", Group: "Tasqueue", Title: "Poison pill",
		Subtitle: "Every attempt fails; OnError spawns cleanup jobs",
		Blurb: "A job that always fails exhausts its retry budget and goes terminal. Each terminal failure triggers the " +
			"OnError list, so a poison job still produces work — and still consumes attempts.",
		WhatToWatch: []string{
			"All attempts fail; failed jobs accumulate.",
			"On-error jobs appear as extra started work after failures.",
			"Raise retries and the same jobs burn more attempts before giving up.",
		},
		Knobs: tasqueueKnobs,
		Preset: map[string]float64{
			"burst_count": 10, "fail_p": 1, "max_retries": 2, "on_error_jobs": 2, "service_ms": 5, "sim_end_ms": 5000,
		},
		DefaultSeed: 42,
		Run:         executeTasqueue,
	},
}

// scenarios is the process-wide registry. Built-in scenarios register here
// from init; a researcher's main may call Register before cli.Main.
var scenarios = map[string]*Scenario{}

// Register adds s to the catalog used by run, export, list, serve and sweep.
// It panics on an empty id, a nil Run, or a duplicate id: registration is
// normally an init-time declaration, and a silent overwrite would hide a
// collision between two models.
func Register(s Scenario) {
	if s.ID == "" {
		panic("lab: Register requires a scenario ID")
	}
	if s.Run == nil {
		panic("lab: Register requires a Run function for scenario " + s.ID)
	}
	if _, dup := scenarios[s.ID]; dup {
		panic("lab: duplicate scenario ID " + s.ID)
	}
	scenarios[s.ID] = &s
}

// Built-in scenarios register through the same public path as a researcher's
// scenario.
func init() {
	for _, list := range [][]*Scenario{temporalScenarios, tasqueueScenarios} {
		for _, s := range list {
			s.Charts = chartsFor(s.Model)
			s.Series = seriesFor(s.Model)
			Register(*s)
		}
	}
}

// Catalog returns every scenario, grouped and sorted for the picker.
func Catalog() []Info {
	ids := make([]string, 0, len(scenarios))
	for id := range scenarios {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := scenarios[ids[i]], scenarios[ids[j]]
		if a.Group != b.Group {
			// Temporal first: it is the deeper model.
			if a.Group == "Temporal" {
				return true
			}
			if b.Group == "Temporal" {
				return false
			}
			return a.Group < b.Group
		}
		return a.ID < b.ID
	})
	out := make([]Info, 0, len(ids))
	for _, id := range ids {
		out = append(out, scenarios[id].info())
	}
	return out
}
