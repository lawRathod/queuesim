package validation

import "math"

// erlangC returns the Erlang C probability for c servers and offered load a
// (a < c): the steady-state probability that an arrival must wait because all
// servers are busy. The denominator is the Erlang B normalizer plus the
// waiting term.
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

// erlangB returns the Erlang B blocking probability for c servers and offered
// load a: the loss probability of an M/M/c/c system.
func erlangB(c int, offered float64) float64 {
	sum := 1.0
	term := 1.0
	for k := 1; k <= c; k++ {
		term *= offered / float64(k)
		sum += term
	}
	return term / sum
}

// mm1K returns the M/M/1/K blocking probability and mean number in the
// system from the closed forms:
//
//	P_K = (1-rho) rho^K / (1-rho^(K+1))
//	L   = rho/(1-rho) - (K+1) rho^(K+1)/(1-rho^(K+1))
func mm1K(lambda, mu float64, k int) (blocking, system float64) {
	rho := lambda / mu
	rhoK1 := math.Pow(rho, float64(k+1))
	denom := 1 - rhoK1
	blocking = (1 - rho) * math.Pow(rho, float64(k)) / denom
	system = rho/(1-rho) - float64(k+1)*rhoK1/denom
	return blocking, system
}

// mm1KBirthDeath computes M/M/1/K blocking and mean system size from the
// normalized birth-death distribution pi_n proportional to rho^n, an
// independent check of the closed forms in mm1K.
func mm1KBirthDeath(lambda, mu float64, k int) (blocking, system float64) {
	rho := lambda / mu
	pi := make([]float64, k+1)
	z := 0.0
	for n := range pi {
		pi[n] = math.Pow(rho, float64(n))
		z += pi[n]
	}
	for n := range pi {
		pi[n] /= z
		system += float64(n) * pi[n]
	}
	return pi[k], system
}

// machineRepair returns the exact stationary values for the M/M/c//N
// machine-repair model. State n is the number of machines down (waiting for
// or receiving repair). With r = MTTR/MTBF, the birth-death distribution is
//
//	p_n proportional to C(N,n) r^n for n <= c, and
//	p_n = p_{n-1} (N-n+1) r / c for n > c.
//
// The failure rate per running machine is 1/MTBF, so the long-run rate at
// which machines fail is (N - Ldown)/MTBF.
func machineRepair(N, c int, mtbf, mttr float64) (lq, ldown, wq, wdown, lambda float64) {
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
