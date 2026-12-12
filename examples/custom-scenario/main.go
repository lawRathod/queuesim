// Command custom-scenario is a complete queuesim binary with a researcher's
// own model: an M/M/c queue with failures and fixed-delay retries. It uses
// the public lab package and the same CLI as the built-in scenarios.
//
//	go run ./examples/custom-scenario list
//	go run ./examples/custom-scenario run -scenario mmc-retry
//	go run ./examples/custom-scenario serve
package main

import (
	"fmt"
	"time"

	"github.com/lawRathod/queuesim/cli"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/lab"
	"github.com/lawRathod/queuesim/model"
)

const scenarioID = "mmc-retry"

var knobs = []lab.Knob{
	{Key: "arrival_rate", Label: "Arrival rate", Group: "Workload", Kind: "slider",
		Help: "Poisson arrivals per simulated second.", Unit: "/s", Min: 1, Max: 200, Step: 1, Default: 40},
	{Key: "servers", Label: "Servers", Group: "Capacity", Kind: "slider",
		Help: "Concurrent service slots (the c in M/M/c).", Min: 1, Max: 16, Step: 1, Default: 4},
	{Key: "service_ms", Label: "Mean service time", Group: "Capacity", Kind: "number",
		Help: "Mean exponential service time per attempt.", Unit: "ms", Min: 1, Max: 500, Step: 5, Default: 50},
	{Key: "fail_p", Label: "Failure probability", Group: "Reliability", Kind: "slider",
		Help: "Probability that one attempt fails and is retried.", Min: 0, Max: 1, Step: 0.05, Default: 0.2},
	{Key: "max_retries", Label: "Max retries", Group: "Reliability", Kind: "number",
		Help: "Retries after the first attempt. 0 = the first failure is terminal.", Min: 0, Max: 10, Step: 1, Default: 3},
	{Key: "retry_ms", Label: "Retry delay", Group: "Reliability", Kind: "number",
		Help: "Fixed delay before a failed attempt is retried.", Unit: "ms", Min: 0, Max: 5000, Step: 50, Default: 200},
	{Key: "sim_end_ms", Label: "Horizon", Group: "Run", Kind: "number",
		Help: "How much simulated time to run.", Unit: "ms", Min: 1000, Max: 60000, Step: 1000, Default: 20000},
}

var preset = map[string]float64{
	"arrival_rate": 40,
	"servers":      4,
	"service_ms":   50,
	"fail_p":       0.2,
	"max_retries":  3,
	"retry_ms":     200,
	"sim_end_ms":   20000,
}

var series = []lab.SeriesMeta{
	{Key: "queue_depth", Label: "Waiting jobs", Unit: "jobs", Kind: "gauge"},
	{Key: "in_flight", Label: "In service", Unit: "jobs", Kind: "gauge"},
	{Key: "started", Label: "Jobs started", Unit: "jobs", Kind: "counter"},
	{Key: "attempts", Label: "Attempts", Unit: "attempts", Kind: "counter"},
	{Key: "completed", Label: "Completed", Unit: "jobs", Kind: "counter"},
	{Key: "failed", Label: "Failed", Unit: "jobs", Kind: "counter"},
	{Key: "retries", Label: "Retries", Unit: "attempts", Kind: "counter"},
	{Key: "started_rate", Label: "Started", Unit: "/s", Kind: "rate"},
	{Key: "completed_rate", Label: "Completed", Unit: "/s", Kind: "rate"},
	{Key: "attempts_rate", Label: "Attempts", Unit: "/s", Kind: "rate"},
	{Key: "retries_rate", Label: "Retries", Unit: "/s", Kind: "rate"},
	{Key: "failed_rate", Label: "Failed", Unit: "/s", Kind: "rate"},
}

var rateSources = map[string]string{
	"started_rate":   "started",
	"completed_rate": "completed",
	"attempts_rate":  "attempts",
	"retries_rate":   "retries",
	"failed_rate":    "failed",
}

var charts = []lab.Chart{
	{Title: "Queue and service", Unit: "jobs", Series: []string{"queue_depth", "in_flight"},
		Note: "Jobs waiting for a server versus jobs currently being served."},
	{Title: "Throughput", Unit: "/s", Series: []string{"started_rate", "completed_rate", "attempts_rate"},
		Note: "Attempts exceed completions when failures drive retries."},
	{Title: "Failures and retries", Unit: "/s", Series: []string{"failed_rate", "retries_rate"}},
}

func main() {
	lab.Register(scenario())
	cli.Main()
}

func scenario() lab.Scenario {
	return lab.Scenario{
		ID:       scenarioID,
		Model:    "mmc",
		Group:    "Examples",
		Title:    "M/M/c with retries",
		Subtitle: "Four servers, 20% attempt failures, three retries",
		Blurb:    "A Poisson arrival stream feeds c exponential servers. A failed attempt waits a fixed retry delay and re-enters the same queue, so retries compete with new arrivals for the same service capacity.",
		WhatToWatch: []string{
			"Queue depth grows once offered load (arrival rate × service time) exceeds c.",
			"Attempts per start rises above 1.0 as failures consume retries.",
			"Lower the server count or raise the failure probability and watch completions fall behind arrivals.",
		},
		Knobs:       knobs,
		Preset:      preset,
		DefaultSeed: 42,
		Charts:      charts,
		Series:      series,
		Run:         run,
	}
}

func run(vals map[string]float64, requestedSeed int64) (out *lab.Run, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("simulation failed: %v", r)
		}
	}()

	horizon := int64(vals["sim_end_ms"])
	servers := int(vals["servers"])
	failP := vals["fail_p"]
	maxRetries := int(vals["max_retries"])
	retryMs := int64(vals["retry_ms"])

	sim, err := core.NewSimulation(requestedSeed, core.FIFOPolicy{})
	if err != nil {
		return nil, err
	}
	b := model.NewTopologyBuilder(sim)
	b.AddQueue("waiting", 0)
	b.AddQueue("finished", 0)
	b.AddProcessor(model.ProcessorConfig{
		Name:        "servers",
		Budget:      servers,
		ServiceRate: 1 / vals["service_ms"],
		ServiceSrc:  sim.Substream("mmc.service"),
	})
	b.Feed(b.Queue("waiting"), b.Processor("servers"))
	b.Connect(b.Processor("servers"), b.Queue("finished"), nil)
	b.SetPump(1)
	b.SetEnd(horizon)

	waiting := b.Queue("waiting")
	finished := b.Queue("finished")
	serversProc := b.Processor("servers")
	failRNG := sim.Substream("mmc.failures")

	var src *model.ArrivalSource
	var attempts, completed, failed, retries uint64
	trace := lab.NewTrace(series, horizon)

	b.AddHook(func(now core.SimTime) {
		// Process completions at the same tick, before sampling: a failed
		// attempt either re-enters the waiting queue or becomes terminal.
		done, _, _ := finished.DrainToTick(now)
		for _, task := range done {
			attempts++
			if failRNG.Float64() >= failP {
				completed++
				continue
			}
			if int(task.Attempt) <= maxRetries {
				retries++
				task.Attempt++
				waiting.AddAt(task, now.Add(retryMs))
			} else {
				failed++
			}
		}

		trace.Maybe(now.Int64(), func() map[string]float64 {
			return map[string]float64{
				"queue_depth": float64(waiting.Len() + serversProc.InputLen()),
				"in_flight":   float64(serversProc.InFlight()),
				"started":     float64(src.Count()),
				"attempts":    float64(attempts),
				"completed":   float64(completed),
				"failed":      float64(failed),
				"retries":     float64(retries),
			}
		})
	})

	src = model.NewPoissonSource(sim, model.ArrivalConfig{
		Queue: waiting,
		EndMs: horizon,
		Name:  "mmc.arrivals",
	}, vals["arrival_rate"]/1000)
	src.Start()

	begin := time.Now()
	topo, err := b.Build()
	if err != nil {
		return nil, err
	}
	topo.Run()
	wall := time.Since(begin).Milliseconds()
	trace.Finish(rateSources)

	started := src.Count()
	elapsed := horizon
	if n := len(trace.T); n > 0 {
		elapsed = trace.T[n-1]
	}
	goodput := 0.0
	if elapsed > 0 {
		goodput = float64(completed) / (float64(elapsed) / 1000)
	}
	aps := 0.0
	if started > 0 {
		aps = float64(attempts) / float64(started)
	}
	peak := trace.Peak("queue_depth")

	metrics := []lab.Metric{
		{Key: "started", Label: "Jobs started", Value: float64(started), Unit: "jobs", Precision: 0,
			Help: "Poisson arrivals admitted during the run."},
		{Key: "completed", Label: "Completed", Value: float64(completed), Unit: "jobs", Precision: 0,
			Help: "Jobs whose final attempt succeeded."},
		{Key: "failed", Label: "Failed", Value: float64(failed), Unit: "jobs", Precision: 0, Tone: toneBad(failed > 0),
			Help: "Jobs whose retry budget ran out."},
		{Key: "retries", Label: "Retries", Value: float64(retries), Unit: "attempts", Precision: 0, Tone: toneWarn(retries > 0),
			Help: "Failed attempts re-queued after the fixed retry delay."},
		{Key: "attempts_per_start", Label: "Attempts per start", Value: aps, Unit: "×", Precision: 2, Tone: toneWarn(aps > 1.05),
			Help: "Service attempts ÷ jobs started. 1.0 means every job succeeded first try."},
		{Key: "goodput", Label: "Goodput", Value: goodput, Unit: "/s", Precision: 2,
			Help: "Successful completions per simulated second."},
		{Key: "peak_backlog", Label: "Peak waiting", Value: peak, Unit: "jobs", Precision: 0, Tone: toneWarn(peak > 0),
			Help: "Largest waiting line at any sampled instant."},
	}

	run := &lab.Run{
		Model:    "mmc",
		Seed:     requestedSeed,
		SimEndMs: horizon,
		WallMs:   wall,
		Series:   series,
		Charts:   charts,
		T:        trace.T,
		V:        trace.V,
		Metrics:  metrics,
		Digest: fmt.Sprintf("mmc/v1 started=%d attempts=%d completed=%d failed=%d retries=%d peak=%g",
			started, attempts, completed, failed, retries, peak),
	}
	run.Insights = insights(vals, metrics, peak)
	run.Notes = []string{fmt.Sprintf("Sampled every %d simulated ms (%d points).", trace.Stride, len(trace.T))}
	return run, nil
}

func insights(vals map[string]float64, metrics []lab.Metric, peak float64) []lab.Insight {
	var out []lab.Insight
	metric := func(key string) float64 {
		for _, m := range metrics {
			if m.Key == key {
				return m.Value
			}
		}
		return 0
	}
	offered := vals["arrival_rate"] * vals["service_ms"] / (1000 * vals["servers"])
	if offered > 1 {
		out = append(out, lab.Insight{
			Tone:  "warn",
			Title: "Offered load exceeds capacity",
			Detail: fmt.Sprintf("Arrival rate × service time ÷ servers = %.2f. Above 1.0 the waiting line grows without a bound and only retries can make it worse.",
				offered),
		})
	}
	if aps := metric("attempts_per_start"); aps > 1.05 {
		out = append(out, lab.Insight{
			Tone:  "warn",
			Title: "Retries amplify the load",
			Detail: fmt.Sprintf("%.2f attempts per job. Every retry re-enters the same waiting line and consumes another service slot.",
				aps),
		})
	}
	if peak > 0 && metric("completed") < metric("started") {
		out = append(out, lab.Insight{
			Tone:   "warn",
			Title:  "The horizon cut the run short",
			Detail: "The waiting line never emptied, so some admitted jobs had not completed when the run ended.",
		})
	}
	if metric("started") > 0 && metric("completed") == metric("started") && metric("failed") == 0 {
		out = append(out, lab.Insight{
			Tone:   "good",
			Title:  "Every job completed",
			Detail: "All admitted jobs eventually succeeded; the retry budget was enough.",
		})
	}
	return out
}

func toneBad(on bool) string {
	if on {
		return "bad"
	}
	return ""
}

func toneWarn(on bool) string {
	if on {
		return "warn"
	}
	return ""
}
