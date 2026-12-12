package validation

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"github.com/lawRathod/queuesim/experiment"
	"github.com/lawRathod/queuesim/godes/core"
	"github.com/lawRathod/queuesim/godes/core/dists"
	"github.com/lawRathod/queuesim/model"
)

// parallel lets each experiment use every core; results don't depend on it.
var parallel = runtime.GOMAXPROCS(0)

const (
	rootSeed     = int64(2026)
	serviceMs    = 100.0
	horizonMs    = int64(400_000)
	warmupMs     = int64(40_000)
	replications = 20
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

// mg1UniformCfg gives the uniform-service M/G/1 case the standard 400 s
// window: uniform service has much lower variance than exponential, so its
// queue length is less sensitive to the realized load.
var mg1UniformCfg = runCfg{horizon: horizonMs, warmup: warmupMs, reps: 20}

// capacityCfg gives the M/M/1/K case a longer window: blocking probability is
// sensitive to the realized load (a 1% high arrival rate moves P_K by about
// 4% at rho = 0.8), so let the realized rate converge before the CI must
// cover theory.
var capacityCfg = runCfg{horizon: 1_000_000, warmup: 100_000, reps: 20}

// jacksonCfg gives the open Jackson network a longer window: the app queue is
// nearly always empty (Lq is a few thousandths), so its time average needs
// more samples to produce a CI tight enough to contain theory.
var jacksonCfg = runCfg{horizon: 1_000_000, warmup: 100_000, reps: 20}

// multiclassCfg gives the two-class M/G/1 case a longer window: the mixed
// service distribution has a heavy tail (class 1 has mean 150 ms), so more
// completions reduce the replication variance enough for the 95% CI to
// cover theory without a tolerance band.
var multiclassCfg = runCfg{horizon: 1_000_000, warmup: 100_000, reps: 20}

// TestMM1 checks the two standard M/M/1 operating points. Queue length is the
// waiting line (the processor's input buffer); wait is sojourn minus the
// known mean service time.
func TestMM1(t *testing.T) {
	t.Parallel()
	for _, rho := range []float64{0.5, 0.8} {
		t.Run(fmt.Sprintf("rho=%.1f", rho), func(t *testing.T) {
			t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// TestMM1Feedback checks an M/M/1 station with Bernoulli feedback. External
// arrivals have rate lambda; each service completion returns to the same
// queue with probability p and otherwise exits. The server therefore sees
// lambda_eff = lambda/(1-p) and rho = lambda_eff * S, while each task makes
// 1/(1-p) service visits on average. The exit hook observes the exiting
// completion, so sojourn is measured from the original BornMs.
func TestMM1Feedback(t *testing.T) {
	t.Parallel()
	const (
		lambda    = 0.002 // external arrivals per ms
		feedback  = 0.5
		rho       = lambda * serviceMs / (1 - feedback)
		queueLen  = rho * rho / (1 - rho)
		sojournMs = serviceMs / ((1 - feedback) * (1 - rho))
	)
	t.Logf("rho=%.4f  Lq=%.4f  E[sojourn]=%.4f ms", rho, queueLen, sojournMs)

	res := run(t, baseRun.reps, feedbackRun(baseRun))
	assertTheory(t, res, "mean_queue_len", queueLen)
	assertTheory(t, res, "mean_sojourn_ms", sojournMs)
	assertLittle(t, res)
}

// TestJacksonOpenNetwork checks the open Jackson network
// lb -> app -> db -> app, with app exiting with probability 0.3. The visit
// ratios come from the traffic equations: v_app = 1/0.3 and
// v_db = 0.7/0.3. Each station is an independent M/M/1 or M/M/4 at steady
// state, and the end-to-end sojourn is the visit-weighted sum of the station
// sojourns.
func TestJacksonOpenNetwork(t *testing.T) {
	t.Parallel()
	const (
		lambda     = 0.008 // external arrivals per ms
		appToDB    = 0.7
		lbService  = 10.0
		appService = 30.0
		dbService  = 20.0
		appServers = 4
	)

	// Traffic equations: v_lb = 1, v_app = 1 + 0.7*v_app, v_db = 0.7*v_app.
	vApp := 1 / (1 - appToDB)
	vDB := appToDB / (1 - appToDB)
	lambdaApp := lambda * vApp
	lambdaDB := lambda * vDB

	rhoLB := lambda * lbService
	lqLB := rhoLB * rhoLB / (1 - rhoLB)
	wqLB := rhoLB * lbService / (1 - rhoLB)

	offeredApp := lambdaApp * appService
	cProb := erlangC(appServers, offeredApp)
	wqApp := cProb * appService / (float64(appServers) - offeredApp)
	lqApp := lambdaApp * wqApp

	rhoDB := lambdaDB * dbService
	lqDB := rhoDB * rhoDB / (1 - rhoDB)
	wqDB := rhoDB * dbService / (1 - rhoDB)

	sojournMs := (lbService + wqLB) +
		vApp*(appService+wqApp) +
		vDB*(dbService+wqDB)
	t.Logf("visit ratios: app=%.4f db=%.4f; lambda: app=%.6f db=%.6f", vApp, vDB, lambdaApp, lambdaDB)
	t.Logf("Erlang C: c=%d a=%.4f C=%.6f; Lq lb=%.4f app=%.4f db=%.4f; E[sojourn]=%.4f ms",
		appServers, offeredApp, cProb, lqLB, lqApp, lqDB, sojournMs)

	res := run(t, jacksonCfg.reps, jacksonRun(jacksonCfg))
	assertTheory(t, res, "lb_queue_len", lqLB)
	assertTheory(t, res, "app_queue_len", lqApp)
	assertTheory(t, res, "db_queue_len", lqDB)
	assertTheory(t, res, "mean_queue_len", lqLB+lqApp+lqDB)
	assertTheory(t, res, "mean_sojourn_ms", sojournMs)
	assertLittle(t, res)
}

// TestMulticlassMG1 checks a two-class M/G/1 FCFS queue. Class 0 arrives as
// Poisson(0.004/ms) with exponential service mean 50 ms; class 1 arrives as
// Poisson(0.002/ms) with exponential service mean 150 ms. Both classes share
// one server and one FIFO queue, so every class sees the same wait
// distribution. Pollaczek-Khinchine with the mixed service time gives
// Wq = lambda*E[S^2]/(2(1-rho)); the sojourn adds each class's own service
// mean.
func TestMulticlassMG1(t *testing.T) {
	t.Parallel()
	const (
		lambda0 = 0.004
		lambda1 = 0.002
		mean0   = 50.0
		mean1   = 150.0
	)
	lambda := lambda0 + lambda1
	rho := lambda0*mean0 + lambda1*mean1
	es2 := (lambda0/lambda)*2*mean0*mean0 + (lambda1/lambda)*2*mean1*mean1
	wq := lambda * es2 / (2 * (1 - rho))
	lq := lambda * wq
	sojourn0 := mean0 + wq
	sojourn1 := mean1 + wq

	t.Logf("lambda=%.4f rho=%.4f E[S^2]=%.1f Wq=%.4f Lq=%.4f sojourn0=%.4f sojourn1=%.4f",
		lambda, rho, es2, wq, lq, sojourn0, sojourn1)

	res := run(t, multiclassCfg.reps, multiclassRun(multiclassCfg))
	assertTheory(t, res, "mean_queue_len", lq)
	assertTheory(t, res, "mean_sojourn_class0_ms", sojourn0)
	assertTheory(t, res, "mean_sojourn_class1_ms", sojourn1)
	assertLittle(t, res)
}

// TestMG1Uniform checks an M/G/1 FCFS queue with Poisson arrivals at
// 0.008/ms and uniform service on [50, 150] ms. Pollaczek-Khinchine gives
// Wq = lambda*E[S^2]/(2(1-rho)); the uniform second moment is
// (150-50)^2/12 + 100^2. The service samples come from a ServiceDist built
// on a named substream, so each replication reproduces its own trace.
func TestMG1Uniform(t *testing.T) {
	t.Parallel()
	const (
		lambda = 0.008
		meanS  = 100.0
		varS   = (150.0 - 50.0) * (150.0 - 50.0) / 12
	)
	es2 := varS + meanS*meanS
	rho := lambda * meanS
	wq := lambda * es2 / (2 * (1 - rho))
	lq := lambda * wq

	t.Logf("lambda=%.4f rho=%.4f E[S^2]=%.4f Wq=%.4f Lq=%.4f", lambda, rho, es2, wq, lq)

	res := run(t, mg1UniformCfg.reps, uniformMG1Run(lambda, mg1UniformCfg))
	assertTheory(t, res, "mean_queue_len", lq)
	assertTheory(t, res, "mean_wait_ms", wq)
	assertLittle(t, res)
}

// TestMM1K checks M/M/1/K with K = 5, lambda = 0.008/ms, and mean service
// 100 ms (rho = 0.8). Blocking is Blocked/(Blocked + accepted arrivals) after
// warm-up; L is the time average of the processor's input plus in-flight. The
// closed forms are cross-checked against the birth-death distribution.
func TestMM1K(t *testing.T) {
	t.Parallel()
	const (
		lambda  = 0.008
		servers = 1
		k       = 5
	)
	rho := lambda * serviceMs
	blocking, system := mm1K(lambda, 1/serviceMs, k)
	blockingBD, systemBD := mm1KBirthDeath(lambda, 1/serviceMs, k)
	if math.Abs(blocking-blockingBD) > 1e-12 || math.Abs(system-systemBD) > 1e-12 {
		t.Fatalf("closed form and birth-death disagree: P_K %.12f/%.12f L %.12f/%.12f",
			blocking, blockingBD, system, systemBD)
	}
	t.Logf("rho=%.4f P_K=%.6f L=%.6f (birth-death P_K=%.6f L=%.6f)",
		rho, blocking, system, blockingBD, systemBD)

	res := run(t, baseRun.reps, finiteCapacityRun(lambda, servers, k, capacityCfg))
	assertTheory(t, res, "blocking_probability", blocking)
	assertTheory(t, res, "mean_system_len", system)
	assertLittle(t, res)
}

// TestMMcLoss checks Erlang loss M/M/3/3: lambda = 0.02/ms, mean service
// 100 ms (offered load a = 2), Budget 3, Capacity 3. With no waiting room the
// blocking probability is Erlang B, and L = a(1-B).
func TestMMcLoss(t *testing.T) {
	t.Parallel()
	const (
		lambda  = 0.02
		servers = 3
	)
	offered := lambda * serviceMs
	blocking := erlangB(servers, offered)
	system := offered * (1 - blocking)
	t.Logf("a=%.4f Erlang B=%.6f L=%.6f", offered, blocking, system)

	res := run(t, baseRun.reps, finiteCapacityRun(lambda, servers, servers, baseRun))
	assertTheory(t, res, "blocking_probability", blocking)
	assertTheory(t, res, "mean_system_len", system)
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

// uniformMG1Run builds the M/G/1 FCFS case: Poisson arrivals at lambda and
// uniform service on [50, 150] ms. The distribution draws from a named
// substream of the replication's simulation, so every task samples in
// dispatch order and the run is reproducible.
func uniformMG1Run(lambda float64, cfg runCfg) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("waiting", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "server", Budget: 1,
			ServiceDist: dists.NewUniform(50, 150, sim.Substream("validation.mg1uniform.service")),
		})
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

// finiteCapacityRun builds an M/M/c station with a station capacity: Budget
// bounds concurrent service and Capacity bounds input plus in-flight. Poisson
// arrivals enter an unbounded waiting queue, and the exact-time wake path
// delivers them to the processor, where any task beyond the station capacity
// is blocked and dropped. Blocking is measured after warm-up as
// Blocked/(Blocked + accepted arrivals); L is the time average of the
// processor's input plus in-flight.
func finiteCapacityRun(lambda float64, budget, capacity int, cfg runCfg) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("waiting", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "server", Budget: budget, Capacity: capacity,
			ServiceRate: 1 / serviceMs,
			ServiceSrc:  sim.Substream("validation.capacity.service"),
		})
		b.Feed(b.Queue("waiting"), b.Processor("server"))
		b.SetEnd(cfg.horizon)

		waiting := b.Queue("waiting")
		server := b.Processor("server")
		queueLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		systemLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		var sojournSum float64
		var sojournN int64
		var arrivalsAtWarmup, blockedAtWarmup uint64
		sampledWarmup := false

		var src *model.ArrivalSource
		server.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() >= cfg.warmup {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= cfg.warmup {
				arrivalsAtWarmup = src.Count()
				blockedAtWarmup = server.Blocked()
				sampledWarmup = true
			}
			q := float64(server.InputLen())
			queueLen.Observe(now.Int64(), q)
			systemLen.Observe(now.Int64(), q+float64(server.InFlight()))
		})

		src = model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: waiting,
			EndMs: cfg.horizon,
			Name:  "validation.capacity.arrivals",
		}, lambda)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		arrivals := float64(src.Count() - arrivalsAtWarmup)
		blocked := float64(server.Blocked() - blockedAtWarmup)
		accepted := arrivals - blocked
		blocking := 0.0
		if arrivals > 0 {
			blocking = blocked / arrivals
		}
		meanSojourn := sojournSum / float64(sojournN)
		throughput := accepted / float64(cfg.horizon-cfg.warmup)
		return map[string]float64{
			"blocking_probability": blocking,
			"mean_queue_len":       queueLen.Mean(),
			"mean_system_len":      systemLen.Mean(),
			"mean_sojourn_ms":      meanSojourn,
			"throughput":           throughput,
		}, nil
	}
}

// multiclassRun builds one FCFS queue and server shared by two Poisson
// classes. Each class carries its own exponential service rate, so the
// processor samples the class's service time from ServiceSrc in dispatch
// order.
func multiclassRun(cfg runCfg) experiment.RunFunc {
	const (
		class0 = model.TaskClass(0)
		class1 = model.TaskClass(1)
	)
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("waiting", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "server", Budget: 1,
			ClassService: map[model.TaskClass]model.ClassService{
				class0: {ServiceRate: 1.0 / 50.0},
				class1: {ServiceRate: 1.0 / 150.0},
			},
			ServiceSrc: sim.Substream("validation.multiclass.service"),
		})
		b.Feed(b.Queue("waiting"), b.Processor("server"))
		b.SetEnd(cfg.horizon)

		waiting := b.Queue("waiting")
		server := b.Processor("server")
		queueLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		systemLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		var sojournSum [2]float64
		var sojournN [2]int64
		var allSum float64
		var allN int64
		var servedAtWarmup uint64
		sampledWarmup := false

		server.OnComplete(func(task model.Task, at core.SimTime) {
			if at.Int64() < cfg.warmup {
				return
			}
			sojourn := float64(at.Int64() - task.BornMs)
			sojournSum[task.Class] += sojourn
			sojournN[task.Class]++
			allSum += sojourn
			allN++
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

		src0 := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue:   waiting,
			EndMs:   cfg.horizon,
			Name:    "validation.multiclass.class0",
			FirstID: 1,
			Class:   class0,
		}, 0.004)
		src1 := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue:   waiting,
			EndMs:   cfg.horizon,
			Name:    "validation.multiclass.class1",
			FirstID: 1_000_001,
			Class:   class1,
		}, 0.002)
		src0.Start()
		src1.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		throughput := float64(server.Served()-servedAtWarmup) / float64(cfg.horizon-cfg.warmup)
		return map[string]float64{
			"mean_queue_len":         queueLen.Mean(),
			"mean_system_len":        systemLen.Mean(),
			"mean_sojourn_ms":        allSum / float64(allN),
			"mean_sojourn_class0_ms": sojournSum[0] / float64(sojournN[0]),
			"mean_sojourn_class1_ms": sojournSum[1] / float64(sojournN[1]),
			"throughput":             throughput,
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

// feedbackRun builds the M/M/1 Bernoulli-feedback loop: every service
// completion returns to the waiting queue with probability 0.5 and otherwise
// leaves the network; the exit hook timestamps the exiting completion.
func feedbackRun(cfg runCfg) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("waiting", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "server", Budget: 1, ServiceRate: 1 / serviceMs,
			ServiceSrc: sim.Substream("validation.feedback.service"),
			Route:      model.RouteProbabilistic,
			RouteSrc:   sim.Substream("validation.feedback.route"),
			ExitWeight: 0.5,
		})
		b.Feed(b.Queue("waiting"), b.Processor("server"))
		b.ConnectWeighted(b.Processor("server"), b.Queue("waiting"), nil, 0.5)
		b.SetEnd(cfg.horizon)

		waiting := b.Queue("waiting")
		server := b.Processor("server")
		queueLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		systemLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		var sojournSum float64
		var sojournN int64
		var exitedAtWarmup uint64
		sampledWarmup := false

		server.OnExit(func(task model.Task, at core.SimTime) {
			if at.Int64() >= cfg.warmup {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= cfg.warmup {
				exitedAtWarmup = server.Exited()
				sampledWarmup = true
			}
			q := float64(waiting.Len() + server.InputLen())
			queueLen.Observe(now.Int64(), q)
			systemLen.Observe(now.Int64(), q+float64(server.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: waiting,
			EndMs: cfg.horizon,
			Name:  "validation.feedback.arrivals",
		}, 0.002)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(server.Exited()-exitedAtWarmup) / float64(cfg.horizon-cfg.warmup)
		return map[string]float64{
			"mean_queue_len":  queueLen.Mean(),
			"mean_system_len": systemLen.Mean(),
			"mean_sojourn_ms": meanSojourn,
			"throughput":      throughput,
		}, nil
	}
}

// jacksonRun builds the open Jackson network lb -> app -> db -> app. The app
// processor sends 70% of completions to db and exits the other 30%; the exit
// hook timestamps the end-to-end sojourn from the original BornMs.
func jacksonRun(cfg runCfg) experiment.RunFunc {
	return func(seed int64) (map[string]float64, error) {
		sim, err := core.NewSimulation(seed, core.FIFOPolicy{})
		if err != nil {
			return nil, err
		}
		b := model.NewTopologyBuilder(sim)
		b.AddQueue("lb", 0)
		b.AddQueue("app", 0)
		b.AddQueue("db", 0)
		b.AddProcessor(model.ProcessorConfig{
			Name: "lb_srv", Budget: 1, ServiceRate: 1.0 / 10.0,
			ServiceSrc: sim.Substream("validation.jackson.lb"),
		})
		b.AddProcessor(model.ProcessorConfig{
			Name: "app_srv", Budget: 4, ServiceRate: 1.0 / 30.0,
			ServiceSrc: sim.Substream("validation.jackson.app"),
			Route:      model.RouteProbabilistic,
			RouteSrc:   sim.Substream("validation.jackson.route"),
			ExitWeight: 0.3,
		})
		b.AddProcessor(model.ProcessorConfig{
			Name: "db_srv", Budget: 1, ServiceRate: 1.0 / 20.0,
			ServiceSrc: sim.Substream("validation.jackson.db"),
		})
		b.Feed(b.Queue("lb"), b.Processor("lb_srv"))
		b.Connect(b.Processor("lb_srv"), b.Queue("app"), nil)
		b.Feed(b.Queue("app"), b.Processor("app_srv"))
		b.ConnectWeighted(b.Processor("app_srv"), b.Queue("db"), nil, 0.7)
		b.Feed(b.Queue("db"), b.Processor("db_srv"))
		b.Connect(b.Processor("db_srv"), b.Queue("app"), nil)
		b.SetEnd(cfg.horizon)

		lbQ, appQ, dbQ := b.Queue("lb"), b.Queue("app"), b.Queue("db")
		lb, app, db := b.Processor("lb_srv"), b.Processor("app_srv"), b.Processor("db_srv")
		lbLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		appLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		dbLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		queueLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		systemLen := &experiment.WarmupMean{WarmupMs: cfg.warmup}
		var sojournSum float64
		var sojournN int64
		var exitedAtWarmup uint64
		sampledWarmup := false

		app.OnExit(func(task model.Task, at core.SimTime) {
			if at.Int64() >= cfg.warmup {
				sojournSum += float64(at.Int64() - task.BornMs)
				sojournN++
			}
		})
		b.AddHook(func(now core.SimTime) {
			if !sampledWarmup && now.Int64() >= cfg.warmup {
				exitedAtWarmup = app.Exited()
				sampledWarmup = true
			}
			lq := float64(lbQ.Len() + lb.InputLen())
			aq := float64(appQ.Len() + app.InputLen())
			dq := float64(dbQ.Len() + db.InputLen())
			lbLen.Observe(now.Int64(), lq)
			appLen.Observe(now.Int64(), aq)
			dbLen.Observe(now.Int64(), dq)
			queueLen.Observe(now.Int64(), lq+aq+dq)
			systemLen.Observe(now.Int64(), lq+aq+dq+
				float64(lb.InFlight()+app.InFlight()+db.InFlight()))
		})

		src := model.NewPoissonSource(sim, model.ArrivalConfig{
			Queue: lbQ,
			EndMs: cfg.horizon,
			Name:  "validation.jackson.arrivals",
		}, 0.008)
		src.Start()

		topo, err := b.Build()
		if err != nil {
			return nil, err
		}
		topo.Run()

		meanSojourn := sojournSum / float64(sojournN)
		throughput := float64(app.Exited()-exitedAtWarmup) / float64(cfg.horizon-cfg.warmup)
		return map[string]float64{
			"lb_queue_len":    lbLen.Mean(),
			"app_queue_len":   appLen.Mean(),
			"db_queue_len":    dbLen.Mean(),
			"mean_queue_len":  queueLen.Mean(),
			"mean_system_len": systemLen.Mean(),
			"mean_sojourn_ms": meanSojourn,
			"throughput":      throughput,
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
