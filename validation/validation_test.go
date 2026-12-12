package validation

import (
	"fmt"
	"math"
	"testing"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/model"
)

const (
	rootSeed     = int64(2026)
	serviceMs    = 100.0
	horizonMs    = int64(400_000)
	warmupMs     = int64(40_000)
	replications = 20
	parallel     = 4
)

// runCfg describes one experiment's simulated horizon and replication count.
// Most cases use the package defaults. M/M/1 at rho = 0.8 is deliberately
// longer: its queue length is so sensitive to the realized arrival rate that
// a 1% deviation in the finite sample moves Lq by about 5%. A 1000 s horizon
// makes the realized load converge before the CI is asked to cover theory.
type runCfg struct {
	horizon int64
	warmup  int64
	reps    int
}

var baseRun = runCfg{horizon: horizonMs, warmup: warmupMs, reps: replications}

// TestMM1 checks the two standard M/M/1 operating points. Queue length is the
// waiting line (the processor's input buffer); wait is sojourn minus the
// known mean service time.
func TestMM1(t *testing.T) {
	for _, rho := range []float64{0.5, 0.8} {
		t.Run(fmt.Sprintf("rho=%.1f", rho), func(t *testing.T) {
			cfg := baseRun
			if rho == 0.8 {
				cfg = runCfg{horizon: 1_000_000, warmup: 100_000, reps: 30}
			}
			res := run(t, cfg.reps, queueRun(rho/serviceMs, 1, false, cfg))
			assertTheory(t, res, "mean_queue_len", rho*rho/(1-rho))
			assertTheory(t, res, "mean_wait_ms", rho*serviceMs/(1-rho))
			assertLittle(t, res)
		})
	}
}

// TestMMcErlangC checks M/M/4 at rho = 0.8. Erlang C gives the probability
// that an arrival waits; its mean wait is C * S / (c - a), with a = lambda*S.
func TestMMcErlangC(t *testing.T) {
	const servers = 4
	rho := 0.8
	offered := rho * float64(servers)
	cProb := erlangC(servers, offered)
	wq := cProb * serviceMs / (float64(servers) - offered)
	lq := offered / serviceMs * wq

	t.Logf("Erlang C: c=%d, a=%.2f, C=%.6f", servers, offered, cProb)
	res := run(t, baseRun.reps, queueRun(offered/serviceMs, servers, false, baseRun))
	assertTheory(t, res, "mean_queue_len", lq)
	assertTheory(t, res, "mean_wait_ms", wq)
	assertLittle(t, res)
}

// TestMD1 checks M/D/1 at rho = 0.8 against the Pollaczek-Khinchine result
// Lq = rho^2 / (2(1-rho)) and Wq = rho*S / (2(1-rho)).
func TestMD1(t *testing.T) {
	rho := 0.8
	res := run(t, baseRun.reps, queueRun(rho/serviceMs, 1, true, baseRun))
	assertTheory(t, res, "mean_queue_len", rho*rho/(2*(1-rho)))
	assertTheory(t, res, "mean_wait_ms", rho*serviceMs/(2*(1-rho)))
	assertLittle(t, res)
}

// TestJacksonTandem checks two M/M/1 stations in series at rho = 0.8. Jackson's
// theorem makes each station an independent M/M/1 at steady state, so each
// station's queue length is rho^2/(1-rho) and the total wait is the sum of the
// two station waits.
func TestJacksonTandem(t *testing.T) {
	rho := 0.8
	res := run(t, baseRun.reps, tandemRun(baseRun))
	stationLq := rho * rho / (1 - rho)
	stationWq := rho * serviceMs / (1 - rho)

	assertTheory(t, res, "station1_queue_len", stationLq)
	assertTheory(t, res, "station2_queue_len", stationLq)
	assertTheory(t, res, "mean_queue_len", 2*stationLq)
	assertTheory(t, res, "mean_wait_ms", 2*stationWq)
	assertLittle(t, res)
}

// TestMachineRepair checks the M/M/c//N finite-population model. The analytic
// values come from the birth-death distribution of the number of down
// machines; see machineRepair in theory.go.
//
// The load is deliberately moderate (r = MTTR/MTBF = 0.1, repair utilization
// about 0.45). At high repair utilization the 1 ms dispatch granularity is
// amplified by queueing and the discrete simulation reads a few percent high;
// see docs/modeling.md for measured numbers.
func TestMachineRepair(t *testing.T) {
	const (
		N          = 10
		c          = 2
		mtbf       = 1000.0
		mttr       = 100.0
		reps       = 40
		repairEnd  = int64(400_000)
		repairWarm = int64(100_000)
	)
	res, err := experiment.Run(experiment.Config{
		RootSeed:     rootSeed,
		Replications: reps,
		Parallel:     parallel,
	}, repairRun(N, c, mtbf, mttr, repairEnd, repairWarm))
	if err != nil {
		t.Fatalf("machine repair experiment: %v", err)
	}

	lq, ldown, wq, _, _ := machineRepair(N, c, mtbf, mttr)
	assertTheory(t, res, "mean_queue_len", lq)
	assertTheory(t, res, "mean_wait_ms", wq)
	assertTheory(t, res, "mean_system_len", ldown)
	assertLittle(t, res)
}

// queueRun builds one queue with a Poisson arrival source and a Processor.
// fixed selects a deterministic service time (M/D/1); otherwise the service
// is exponential with the same mean (M/M/1 or M/M/c). The waiting line is the
// in-port queue plus the processor's undelivered input, and L includes the
// tasks in service.
func queueRun(lambda float64, servers int, fixed bool, cfg runCfg) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("waiting", 0)
		cfgProc := model.ProcessorConfig{Name: "server", Budget: servers}
		if fixed {
			cfgProc.ServiceMs = int64(serviceMs)
		} else {
			cfgProc.ServiceRate = 1 / serviceMs
			cfgProc.ServiceSrc = sim.Substream("validation.service")
		}
		b.AddProcessor(cfgProc)
		b.Feed(b.Queue("waiting"), b.Processor("server"))
		b.SetEnd(cfg.horizon)

		waiting := b.Queue("waiting")
		server := b.Processor("server")
		queueLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		systemLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		var sojournSum float64
		var sojournN int64
		var servedAtWarmup uint64
		sampledWarmup := false

		server.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= cfg.warmup {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= cfg.warmup {
				servedAtWarmup = server.Served()
				sampledWarmup = true
			}
			q := float64(waiting.Len() + server.InputLen())
			queueLen.Observe(now.Int64(), q)
			systemLen.Observe(now.Int64(), q+float64(server.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: waiting,
			EndMs: cfg.horizon,
			Name:  "validation.arrivals",
		}, lambda)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(server.Served()-servedAtWarmup) / float64(cfg.horizon-cfg.warmup)
		return map[string]float64{
			"mean_queue_len":  queueLen.Mean(),
			"mean_wait_ms":    meanSojourn - serviceMs,
			"mean_system_len": systemLen.Mean(),
			"mean_sojourn_ms": meanSojourn,
			"throughput":      throughput,
		}, nil
	}
}

// tandemRun builds two single-server stages with exponential service. Each
// task keeps its original BornMs through both stages, so the station-2
// completion hook measures total time in the network.
func tandemRun(cfg runCfg) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("in", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "cut", Budget: 1, ServiceRate: 1 / serviceMs,
			ServiceSrc: sim.Substream("validation.cut"),
		})
		b.AddQueue("mid", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "weld", Budget: 1, ServiceRate: 1 / serviceMs,
			ServiceSrc: sim.Substream("validation.weld"),
		})
		b.Feed(b.Queue("in"), b.Processor("cut"))
		b.Connect(b.Processor("cut"), b.Queue("mid"), nil)
		b.Feed(b.Queue("mid"), b.Processor("weld"))
		b.SetEnd(cfg.horizon)

		in, mid := b.Queue("in"), b.Queue("mid")
		cut, weld := b.Processor("cut"), b.Processor("weld")
		queue1 := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		queue2 := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		systemLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		var sojournSum float64
		var sojournN int64
		var servedAtWarmup uint64
		sampledWarmup := false

		weld.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= cfg.warmup {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= cfg.warmup {
				servedAtWarmup = weld.Served()
				sampledWarmup = true
			}
			q1 := float64(in.Len() + cut.InputLen())
			q2 := float64(mid.Len() + weld.InputLen())
			queue1.Observe(now.Int64(), q1)
			queue2.Observe(now.Int64(), q2)
			systemLen.Observe(now.Int64(), q1+q2+float64(cut.InFlight()+weld.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: in,
			EndMs: cfg.horizon,
			Name:  "validation.arrivals",
		}, 0.8/serviceMs)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(weld.Served()-servedAtWarmup) / float64(cfg.horizon-cfg.warmup)
		return map[string]float64{
			"station1_queue_len": queue1.Mean(),
			"station2_queue_len": queue2.Mean(),
			"mean_queue_len":     queue1.Mean() + queue2.Mean(),
			"mean_wait_ms":       meanSojourn - 2*serviceMs,
			"mean_system_len":    systemLen.Mean(),
			"mean_sojourn_ms":    meanSojourn,
			"throughput":         throughput,
		}, nil
	}
}

// repairRun builds the closed machine-repair loop. All N machines start in
// the up queue; life completions are failures, fix completions return a
// machine to the up queue. Down time is measured from the failure completion
// to the repair completion.
func repairRun(N, c int, mtbf, mttr float64, horizon, warmup int64) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("up", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "life", Budget: N, ServiceRate: 1 / mtbf,
			ServiceSrc: sim.Substream("validation.life"),
		})
		b.AddQueue("broken", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "fix", Budget: c, ServiceRate: 1 / mttr,
			ServiceSrc: sim.Substream("validation.fix"),
		})
		b.Connect(b.Processor("life"), b.Queue("broken"), nil)
		b.Feed(b.Queue("broken"), b.Processor("fix"))
		b.Connect(b.Processor("fix"), b.Queue("up"), nil)
		b.Feed(b.Queue("up"), b.Processor("life"))
		b.SetEnd(horizon)

		up, broken := b.Queue("up"), b.Queue("broken")
		life, fix := b.Processor("life"), b.Processor("fix")
		failedAt := make(map[uint64]int64, N)
		queueLen := &experiment.WarmupMean{WarmupMs: warmup}
		downLen := &experiment.WarmupMean{WarmupMs: warmup}
		var downSum float64
		var downN int64
		var fixedAtWarmup uint64
		sampledWarmup := false

		life.OnComplete(func(task model.Task, at core.SimTime) {
			failedAt[task.ID] = at.Int64()
		})
		fix.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= warmup {
				downSum += float64(at.Int64() - failedAt[task.ID])
				downN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= warmup {
				fixedAtWarmup = fix.Served()
				sampledWarmup = true
			}
			waiting := float64(broken.Len() + fix.InputLen())
			queueLen.Observe(now.Int64(), waiting)
			downLen.Observe(now.Int64(), waiting+float64(fix.InFlight()))
		})

		for i := 0; i < N; i++ {
			up.Add(model.Task{ID: uint64(i + 1), Attempt: 1})
		}

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanDown := downSum / float64(downN)
		throughput := float64(fix.Served()-fixedAtWarmup) / float64(horizon-warmup)
		return map[string]float64{
			"mean_queue_len":  queueLen.Mean(),
			"mean_wait_ms":    meanDown - mttr,
			"mean_system_len": downLen.Mean(),
			"mean_sojourn_ms": meanDown,
			"throughput":      throughput,
		}, nil
	}
}

func run(t *testing.T, reps int, fn experiment.RunFunc) *experiment.Result {
	t.Helper()
	res, err := experiment.Run(experiment.Config{
		RootSeed:     rootSeed,
		Replications: reps,
		Parallel:     parallel,
	}, fn)
	if err != nil {
		t.Fatalf("experiment: %v", err)
	}
	return res
}

func metric(t *testing.T, res *experiment.Result, name string) experiment.MetricSummary {
	t.Helper()
	for _, m := range res.Metrics {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("missing metric %q", name)
	return experiment.MetricSummary{}
}

// assertTheory requires the analytic value to lie inside the replication's
// 95% CI. There is no tolerance band: a systematic model bias fails the test.
func assertTheory(t *testing.T, res *experiment.Result, name string, want float64) {
	t.Helper()
	m := metric(t, res, name)
	if want < m.CILow || want > m.CIHigh {
		t.Errorf("%s: simulation mean %.4f, 95%% CI [%.4f, %.4f]; analytic %.4f is outside the CI",
			name, m.Mean, m.CILow, m.CIHigh, want)
		return
	}
	t.Logf("%-18s simulation %8.4f  CI [%8.4f, %8.4f]  analytic %8.4f",
		name, m.Mean, m.CILow, m.CIHigh, want)
}

// assertLittle checks L = lambda W on the simulation's own estimates. The 1%
// band is far above the finite-window boundary term (O(W/T), at most about
// 0.2% here) and far below the error a broken metric or route would produce.
func assertLittle(t *testing.T, res *experiment.Result) {
	t.Helper()
	l := metric(t, res, "mean_system_len").Mean
	lambda := metric(t, res, "throughput").Mean
	w := metric(t, res, "mean_sojourn_ms").Mean
	residual := l - lambda*w
	tolerance := 0.01 * math.Abs(l)
	if tolerance == 0 {
		tolerance = 1e-9
	}
	if math.Abs(residual) > tolerance {
		t.Errorf("Little's law: L=%.4f, throughput=%.6f, W=%.4f; L-lambda*W=%+.4f exceeds 1%% of L (%.4f)",
			l, lambda, w, residual, tolerance)
		return
	}
	pct := 0.0
	if l != 0 {
		pct = 100 * math.Abs(residual) / math.Abs(l)
	}
	t.Logf("Little's law: L=%.4f  lambda*W=%.4f  residual=%+.4f (%.3f%% of L)",
		l, lambda*w, residual, pct)
}
