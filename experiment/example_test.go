package experiment_test

import (
	"fmt"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
)

// ExampleRun builds an M/M/1 queue, runs 20 replications, and compares the
// mean queue length with the M/M/1 formula Lq = rho^2/(1-rho). A 100 ms mean
// service keeps the 1 ms simulation clock small relative to the service
// time; rho = 0.8 gives a stable queue with visible backlog.
//
// Warm-up is deleted inside the model: the hook feeds InputLen and the
// simulated time to a WarmupMean, which ignores the first 20 seconds.
func ExampleRun() {
	const (
		serviceMs = 100
		rho       = 0.8
		horizonMs = int64(200_000)
		warmupMs  = int64(20_000)
		reps      = 20
	)
	lambda := rho / serviceMs

	res, err := experiment.Run(experiment.Config{
		RootSeed:     2026,
		Replications: reps,
		Parallel:     4,
		Parameters: map[string]any{
			"model":      "mm1",
			"service_ms": serviceMs,
			"rho":        rho,
			"warmup_ms":  warmupMs,
		},
	}, func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("in", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name:        "server",
			Budget:      1, // one task in service, InputLen is the waiting line
			ServiceRate: 1.0 / serviceMs,
			ServiceSrc:  sim.Substream("mm1.service"),
		})
		b.Feed(b.Queue("in"), b.Processor("server"))
		b.SetEnd(horizonMs)

		wm := &experiment.WarmupMean{WarmupMs: warmupMs}
		server := b.Processor("server")
		b.AddHook(func(now core.SimTime) {
			wm.Observe(now.Int64(), float64(server.InputLen()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: b.Queue("in"),
			EndMs: horizonMs,
			Name:  "mm1.arrivals",
		}, lambda)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()
		return map[string]float64{
			"mean_queue_len": wm.Mean(),
			"arrivals":       float64(src.Count()),
			"served":         float64(server.Served()),
		}, nil
	})
	if err != nil {
		panic(err)
	}

	var m experiment.MetricSummary
	for _, summary := range res.Metrics {
		if summary.Name == "mean_queue_len" {
			m = summary
		}
	}
	theory := rho * rho / (1 - rho)
	if theory < m.CILow || theory > m.CIHigh {
		panic(fmt.Sprintf("M/M/1 theory %.3f is outside the 95%% CI [%.3f, %.3f]", theory, m.CILow, m.CIHigh))
	}
	fmt.Printf("mean queue length %.3f, 95%% CI [%.3f, %.3f], theory %.2f\n", m.Mean, m.CILow, m.CIHigh, theory)

	// Output: mean queue length 3.472, 95% CI [3.057, 3.887], theory 3.20
}
