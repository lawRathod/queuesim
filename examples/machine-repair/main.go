// Command machine-repair runs a finite-population machine-repair model: N
// machines each fail after an exponential time-to-failure while up, and c
// repairers each fix one machine at a time with an exponential repair time.
//
//	go run ./examples/machine-repair
//
// The model is a closed loop. The "life" processor holds the running
// machines; a completed lifetime sends the machine to the "broken" queue,
// the "fix" processor repairs it, and its completion sends the machine back
// to the life queue. All N machines are seeded as up before the first tick.
//
// The analytic values come from the birth-death stationary distribution of
// the number of down machines, not from a single M/M/c formula: the failure
// rate falls as more machines are down, which is what makes a finite
// population different from an open queue.
package main

import (
	"fmt"
	"os"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
)

const (
	machines     = 10
	repairers    = 2
	mtbfMs       = 1000.0
	mttrMs       = 100.0
	horizonMs    = int64(400_000)
	warmupMs     = int64(100_000)
	replications = 40
	rootSeed     = int64(2026)
	parallel     = 4
)

func main() {
	res, err := experiment.Run(experiment.Config{
		RootSeed:     rootSeed,
		Replications: replications,
		Parallel:     parallel,
		Parameters: map[string]any{
			"model":      "machine-repair",
			"machines":   machines,
			"repairers":  repairers,
			"mtbf_ms":    mtbfMs,
			"mttr_ms":    mttrMs,
			"horizon_ms": horizonMs,
			"warmup_ms":  warmupMs,
		},
	}, func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("up", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name:        "life",
			Budget:      machines, // every running machine is in service
			ServiceRate: 1 / mtbfMs,
			ServiceSrc:  sim.Substream("repair.life"),
		})
		b.AddQueue("broken", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name:        "fix",
			Budget:      repairers,
			ServiceRate: 1 / mttrMs,
			ServiceSrc:  sim.Substream("repair.fix"),
		})
		b.Connect(b.Processor("life"), b.Queue("broken"), nil)
		b.Feed(b.Queue("broken"), b.Processor("fix"))
		b.Connect(b.Processor("fix"), b.Queue("up"), nil)
		b.Feed(b.Queue("up"), b.Processor("life"))
		b.SetEnd(horizonMs)

		up, broken := b.Queue("up"), b.Queue("broken")
		life, fix := b.Processor("life"), b.Processor("fix")
		failedAt := make(map[uint64]int64, machines)
		queueLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		downLen := &experiment.WarmupMean{WarmupMs: warmupMs}
		var downSum float64
		var downN int64
		var fixedAtWarmup uint64
		sampledWarmup := false

		// A lifetime completion is the instant the machine goes down.
		life.OnComplete(func(task model.Task, at core.SimTime) {
			failedAt[task.ID] = at.Int64()
		})
		// A repair completion is the instant it is up again. Wait is the
		// whole down interval minus the known mean repair time.
		fix.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= warmupMs {
				downSum += float64(at.Int64() - failedAt[task.ID])
				downN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= warmupMs {
				fixedAtWarmup = fix.Served()
				sampledWarmup = true
			}
			waiting := float64(broken.Len() + fix.InputLen())
			queueLen.Observe(now.Int64(), waiting)
			downLen.Observe(now.Int64(), waiting+float64(fix.InFlight()))
		})

		// All machines start up. The queue drains into the life processor
		// on the first pump tick.
		for i := 0; i < machines; i++ {
			up.Add(model.Task{ID: uint64(i + 1), Attempt: 1})
		}

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanDown := downSum / float64(downN)
		throughput := float64(fix.Served()-fixedAtWarmup) / float64(horizonMs-warmupMs)
		return map[string]float64{
			"mean_queue_len":  queueLen.Mean(),
			"mean_wait_ms":    meanDown - mttrMs,
			"mean_system_len": downLen.Mean(),
			"mean_sojourn_ms": meanDown,
			"throughput":      throughput,
		}, nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	lq, ldown, wq, wdown, lambda := repairTheory(machines, repairers, mtbfMs, mttrMs)

	fmt.Printf("Machine repair: %d machines, %d repairers, MTBF %.0f ms, MTTR %.0f ms\n",
		machines, repairers, mtbfMs, mttrMs)
	fmt.Printf("%d replications x %.0f s, warm-up %.0f s, root seed %d\n\n",
		replications, float64(horizonMs)/1000, float64(warmupMs)/1000, rootSeed)
	printSummary("mean queue length", res, "mean_queue_len", lq)
	printSummary("mean wait (ms)", res, "mean_wait_ms", wq)
	printSummary("mean down machines", res, "mean_system_len", ldown)
	printSummary("mean down time (ms)", res, "mean_sojourn_ms", wdown)
	printSummary("throughput (1/ms)", res, "throughput", lambda)
}

// repairTheory returns the exact stationary values for the M/M/c//N
// machine-repair model. State n is the number of machines down (waiting for
// or receiving repair); with r = MTTR/MTBF,
//
//	p_n proportional to C(N,n) r^n  for n <= c, and thereafter
//	p_n = p_{n-1} (N-n+1) r / c.
//
// The failure rate per running machine is 1/MTBF, so the long-run rate at
// which machines go down is (N-Ldown)/MTBF.
func repairTheory(N, c int, mtbf, mttr float64) (lq, ldown, wq, wdown, lambda float64) {
	r := mttr / mtbf
	pi := []float64{1}
	for n := 1; n <= N; n++ {
		pi = append(pi, pi[n-1]*float64(N-n+1)*r/float64(min(n, c)))
	}
	z := 0.0
	for _, p := range pi {
		z += p
	}
	for n, p := range pi {
		p /= z
		if n > c {
			lq += float64(n-c) * p
		}
		ldown += float64(n) * p
	}
	lambda = (float64(N) - ldown) / mtbf
	wq = lq / lambda
	wdown = wq + mttr
	return lq, ldown, wq, wdown, lambda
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
