// Command tandem runs a two-station tandem network: a Poisson arrival stream
// feeds station 1, whose completions feed station 2. Each station is an M/M/1
// queue, and by Jackson's theorem the two stations behave independently in
// steady state.
//
//	go run ./examples/tandem
//
// The total time in system is measured at station 2's completion hook, using
// the task's original arrival time (Task.BornMs). The per-station queue
// lengths are sampled after the pump drains each station.
package main

import (
	"fmt"
	"os"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
)

const (
	serviceMs    = 100.0
	rho          = 0.8
	horizonMs    = int64(200_000)
	warmupMs     = int64(20_000)
	replications = 20
	rootSeed     = int64(2026)
	parallel     = 4
)

func main() {
	lambda := rho / serviceMs

	res, err := experiment.Run(experiment.Config{
		RootSeed:     rootSeed,
		Replications: replications,
		Parallel:     parallel,
		Parameters: map[string]any{
			"model":      "tandem",
			"service_ms": serviceMs,
			"rho":        rho,
			"horizon_ms": horizonMs,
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
			Name:        "cut",
			Budget:      1,
			ServiceRate: 1 / serviceMs,
			ServiceSrc:  sim.Substream("tandem.cut"),
		})
		b.AddQueue("mid", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name:        "weld",
			Budget:      1,
			ServiceRate: 1 / serviceMs,
			ServiceSrc:  sim.Substream("tandem.weld"),
		})
		b.Feed(b.Queue("in"), b.Processor("cut"))
		b.Connect(b.Processor("cut"), b.Queue("mid"), nil)
		b.Feed(b.Queue("mid"), b.Processor("weld"))
		b.SetEnd(horizonMs)

		in, mid := b.Queue("in"), b.Queue("mid")
		cut, weld := b.Processor("cut"), b.Processor("weld")
		queue1 := &experiment.WarmupMean{WarmupMs: warmupMs}
		queue2 := &experiment.WarmupMean{WarmupMs: warmupMs}
		systemLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		var sojournSum float64
		var sojournN int64
		var servedAtWarmup uint64
		sampledWarmup := false

		weld.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= warmupMs {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= warmupMs {
				servedAtWarmup = weld.Served()
				sampledWarmup = true
			}
			q1 := float64(in.Len() + cut.InputLen())
			q2 := float64(mid.Len() + weld.InputLen())
			queue1.Observe(now.Int64(), q1)
			queue2.Observe(now.Int64(), q2)
			systemLen.Observe(now.Int64(),
				q1+q2+float64(cut.InFlight()+weld.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: in,
			EndMs: horizonMs,
			Name:  "tandem.arrivals",
		}, lambda)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(weld.Served()-servedAtWarmup) / float64(horizonMs-warmupMs)
		return map[string]float64{
			"mean_queue_len":     queue1.Mean() + queue2.Mean(),
			"station1_queue_len": queue1.Mean(),
			"station2_queue_len": queue2.Mean(),
			"mean_wait_ms":       meanSojourn - 2*serviceMs,
			"mean_system_len":    systemLen.Mean(),
			"mean_sojourn_ms":    meanSojourn,
			"throughput":         throughput,
		}, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	stationLq := rho * rho / (1 - rho)
	stationWq := rho * serviceMs / (1 - rho)
	totalLq := 2 * stationLq
	totalWq := 2 * stationWq
	totalL := 2 * rho / (1 - rho)
	totalW := totalWq + 2*serviceMs

	fmt.Printf("Two-station Jackson tandem: each M/M/1 with rho=%.2f and mean service %.0f ms\n",
		rho, serviceMs)
	fmt.Printf("%d replications x %.0f s, warm-up %.0f s, root seed %d\n\n",
		replications, float64(horizonMs)/1000, float64(warmupMs)/1000, rootSeed)
	printSummary("station 1 queue length", res, "station1_queue_len", stationLq)
	printSummary("station 2 queue length", res, "station2_queue_len", stationLq)
	printSummary("total queue length", res, "mean_queue_len", totalLq)
	printSummary("total wait (ms)", res, "mean_wait_ms", totalWq)
	printSummary("mean system length", res, "mean_system_len", totalL)
	printSummary("mean sojourn (ms)", res, "mean_sojourn_ms", totalW)
	printSummary("throughput (1/ms)", res, "throughput", lambda)
}

func printSummary(label string, res *experiment.Result, name string, theory float64) {
	for _, m := range res.Metrics {
		if m.Name != name {
			continue
		}
		verdict := "inside CI"
		if theory < m.CILow || theory > m.CIHigh {
			verdict = "OUTSIDE CI"
		}
		fmt.Printf("%-22s %10.3f  [%9.3f, %9.3f]  %10.3f  %s\n",
			label, m.Mean, m.CILow, m.CIHigh, theory, verdict)
		return
	}
	panic("missing metric " + name)
}
