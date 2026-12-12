// Package validation checks the queuesim modeling library against closed-form
// queueing results.
//
// The tests build M/M/1, M/M/4 (Erlang C), M/D/1 (Pollaczek-Khinchine), a
// Jackson tandem, and a finite-population machine-repair model with the
// public model and experiment packages. Each case asserts that the analytic
// mean wait and mean queue length fall inside the 95% confidence interval
// from independent replications, then checks Little's law (L = lambda W) on
// the same run.
//
// Seeds, horizons, and replication counts are fixed. There is no search for a
// lucky seed: changing the root seed changes the sample, and the assertions
// remain statistical statements about the model, not about a particular draw.
// The whole package is designed to run in well under a minute.
//
// Run it with:
//
//	go test -v ./validation
package validation
