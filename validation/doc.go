// Package validation checks every queuesim backend against one declarative
// spec per case.
//
// Each case is a JSON spec file in testdata. TestSpecSuite loads and resolves
// every file, then runs analyze.Run with every backend (bounds, jackson, mva,
// ctmc, simulate) and compares their answers. Each case fixes the simulator's
// seed, replication count, horizon and warm-up, and the CTMC's truncation
// where an open station would otherwise be unbounded. The simulator therefore
// sees the same model as the exact backends, and a rerun sees the same draws.
//
// The cases cover M/M/1 at rho = 0.5 and 0.8, M/M/4 (Erlang C), M/D/1
// (Pollaczek-Khinchine), a Jackson tandem, a finite-population machine-repair
// model, M/M/1 Bernoulli feedback, an open Jackson network, a two-class M/G/1
// FCFS queue, an M/G/1 queue with uniform service, M/M/1/K, Erlang loss
// M/M/3/3, a closed central server, and a two-class closed network. The exact
// backends cross-check each other and the simulator at 99.9% confidence.
//
// M/D/1, uniform-service M/G/1 and two-class M/G/1 have no exact backend, so
// the test adds a "theory" result computed from the closed forms and includes
// it in the comparison. The CTMC is left out of the two-class case: its
// ordered FCFS queue grows exponentially with the task cap, so a cap small
// enough to solve truncates too coarsely for an exact comparison.
//
// Each case asserts the exact list of backends that solved it, zero
// cross-check flags, and the exact number of comparisons. A failure prints
// every flag with both answers. Seeds are fixed; there is no search for a
// lucky seed.
//
// Run it with:
//
//	go test ./validation
package validation
