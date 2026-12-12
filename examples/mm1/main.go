// Command mm1 runs an M/M/1 queue through experiment replications and prints
// the simulated confidence interval next to the closed-form M/M/1 values.
//
//	go run ./examples/mm1
//
// The queue is a Poisson arrival source feeding one Processor with an
// exponential service time. Each replication is independent; experiment
// combines them into a t-based 95% confidence interval for the mean.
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
			"model":      "mm1",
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
		b.AddQueue("waiting", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name:        "server",
			Budget:      1,
			ServiceRate: 1 / serviceMs,
			ServiceSrc:  sim.Substream("mm1.service"),
		})
		b.Feed(b.Queue("waiting"), b.Processor("server"))
		b.SetEnd(horizonMs)

		waiting := b.Queue("waiting")
		server := b.Processor("server")
		queueLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		systemLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		var sojournSum float64
		var sojournN int64
		var servedAtWarmup uint64
		sampledWarmup := false

		server.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= warmupMs {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= warmupMs {
				servedAtWarmup = server.Served()
				sampledWarmup = true
			}
			waitingLen := float64(waiting.Len() + server.InputLen())
			queueLen.Observe(now.Int64(), waitingLen)
			systemLen.Observe(now.Int64(), waitingLen+float64(server.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: waiting,
			EndMs: horizonMs,
			Name:  "mm1.arrivals",
		}, lambda)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(server.Served()-servedAtWarmup) / float64(horizonMs-warmupMs)
		return map[string]float64{
			"mean_queue_len":  queueLen.Mean(),
			"mean_wait_ms":    meanSojourn - serviceMs,
			"mean_system_len": systemLen.Mean(),
			"mean_sojourn_ms": meanSojourn,
			"throughput":      throughput,
		}, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	theoryLq := rho * rho / (1 - rho)
	theoryWq := rho * serviceMs / (1 - rho)
	theoryL := rho / (1 - rho)
	theoryW := theoryWq + serviceMs
	theoryThroughput := rho / serviceMs

	fmt.Printf("M/M/1 queue: rho=%.2f, mean service %.0f ms\n", rho, serviceMs)
	fmt.Printf("%d replications x %.0f s, warm-up %.0f s, root seed %d\n\n",
		replications, float64(horizonMs)/1000, float64(warmupMs)/1000, rootSeed)
	printSummary("mean queue length", res, "mean_queue_len", theoryLq)
	printSummary("mean wait (ms)", res, "mean_wait_ms", theoryWq)
	printSummary("mean system length", res, "mean_system_len", theoryL)
	printSummary("mean sojourn (ms)", res, "mean_sojourn_ms", theoryW)
	printSummary("throughput (1/ms)", res, "throughput", theoryThroughput)
}

// printSummary prints one metric's across-replication mean and 95% CI beside
// its analytic value, marking whether the analytic value falls inside the CI.
func printSummary(label string, res *experiment.Result, name string, theory float64) {
	for _, m := range res.Metrics {
		if m.Name != name {
			continue
		}
		verdict := "inside CI"
		if theory < m.CILow || theory > m.CIHigh {
			verdict = "OUTSIDE CI"
		}
		fmt.Printf("%-20s %10.3f  [%9.3f, %9.3f]  %10.3f  %s\n",
			label, m.Mean, m.CILow, m.CIHigh, theory, verdict)
		return
	}
	panic("missing metric " + name)
}
