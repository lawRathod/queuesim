// Command mmc runs an M/M/c queue through experiment replications and prints
// the simulated confidence interval next to the Erlang C values.
//
//	go run ./examples/mmc
//
// One Processor with Budget = c is the server pool: it dispatches up to c
// tasks at a time, each with an exponential service time. Waiting tasks stay
// in the processor's input buffer, which is the queue-length metric.
package main

import (
	"fmt"
	"os"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
)

const (
	servers      = 4
	serviceMs    = 100.0
	rho          = 0.8
	horizonMs    = int64(200_000)
	warmupMs     = int64(20_000)
	replications = 20
	rootSeed     = int64(2026)
	parallel     = 4
)

func main() {
	offered := rho * servers // a = lambda * service time
	lambda := offered / serviceMs

	res, err := experiment.Run(experiment.Config{
		RootSeed:     rootSeed,
		Replications: replications,
		Parallel:     parallel,
		Parameters: map[string]any{
			"model":      "mmc",
			"servers":    servers,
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
			Name:        "servers",
			Budget:      servers,
			ServiceRate: 1 / serviceMs,
			ServiceSrc:  sim.Substream("mmc.service"),
		})
		b.Feed(b.Queue("waiting"), b.Processor("servers"))
		b.SetEnd(horizonMs)

		waiting := b.Queue("waiting")
		pool := b.Processor("servers")
		queueLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		systemLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		var sojournSum float64
		var sojournN int64
		var servedAtWarmup uint64
		sampledWarmup := false

		pool.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= warmupMs {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= warmupMs {
				servedAtWarmup = pool.Served()
				sampledWarmup = true
			}
			waitingLen := float64(waiting.Len() + pool.InputLen())
			queueLen.Observe(now.Int64(), waitingLen)
			systemLen.Observe(now.Int64(), waitingLen+float64(pool.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: waiting,
			EndMs: horizonMs,
			Name:  "mmc.arrivals",
		}, lambda)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(pool.Served()-servedAtWarmup) / float64(horizonMs-warmupMs)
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

	// Erlang C: probability that an arrival must wait for a free server.
	c := float64(servers)
	cProb := erlangC(servers, offered)
	theoryWq := cProb * serviceMs / (c - offered)
	theoryLq := lambda * theoryWq
	theoryL := theoryLq + offered
	theoryW := theoryWq + serviceMs

	fmt.Printf("M/M/%d queue: rho=%.2f, mean service %.0f ms, offered load a=%.2f\n",
		servers, rho, serviceMs, offered)
	fmt.Printf("%d replications x %.0f s, warm-up %.0f s, root seed %d\n\n",
		replications, float64(horizonMs)/1000, float64(warmupMs)/1000, rootSeed)
	fmt.Printf("Erlang C wait probability %.4f\n\n", cProb)
	printSummary("mean queue length", res, "mean_queue_len", theoryLq)
	printSummary("mean wait (ms)", res, "mean_wait_ms", theoryWq)
	printSummary("mean system length", res, "mean_system_len", theoryL)
	printSummary("mean sojourn (ms)", res, "mean_sojourn_ms", theoryW)
	printSummary("throughput (1/ms)", res, "throughput", lambda)
}

// erlangC returns the Erlang C probability for c servers and offered load a
// (a < c). It is the probability that all servers are busy when an arrival
// finds the system, and therefore that the arrival waits.
func erlangC(c int, offered float64) float64 {
	sum := 1.0
	term := 1.0
	for k := 1; k < c; k++ {
		term *= offered / float64(k)
		sum += term
	}
	term *= offered / float64(c) // offered^c / c!
	top := term * float64(c) / (float64(c) - offered)
	return top / (sum + top)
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
		fmt.Printf("%-20s %10.3f  [%9.3f, %9.3f]  %10.3f  %s\n",
			label, m.Mean, m.CILow, m.CIHigh, theory, verdict)
		return
	}
	panic("missing metric " + name)
}
