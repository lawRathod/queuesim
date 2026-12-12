// Package seed owns GoDES's single run-seed contract: one number identifies a
// run on every leg, because a failure found in one run is only replayable if
// the run is replayable.
//
// The number is supplied by the DSTSEED environment variable, which the
// runtime overlay reads in schedinit before main. The environment wins over
// the config: Config.Seed becomes "the per-leg default used when no global
// seed is given". With DSTSEED unset nothing changes, so every recorded
// artifact stays valid.
//
// Only the run seed is resolved here. Protocol/draw seeds (DrawSeed, CalSeed,
// StabilitySeeds, HopperSeeds, blindSeedSet, …) are frozen inputs, and
// GuardDeclared errors when a global seed is set and disagrees with one of
// them. Derived substreams are untouched by construction.
//
// The environment is read exactly once, behind a sync.Once, for the whole
// process: os.Getenv is a pure function of process-mutable state, so a later
// t.Setenv must not move a config seed while the runtime's schedinit copy
// stays where it was.
//
// This is a stdlib-only leaf package (no model, core or temporal import), so
// the bubble harnesses that link against the patched runtime can import it the
// way they import faultsched.
//
// Precedence and the unseeded path:
//
//	Resolve(x) = Global() when DSTSEED is set and non-zero, else Default(x)
//	Default(x) = x when x != 0, else DefaultRunSeed (42)
//
// Empty and "0" both count as UNSET. dstSetSeed(0) leaves dstSeedState == 0 and
// dstActive() == false, so at the runtime layer DSTSEED=0 IS unset; letting
// Resolve(0) return 0 would zero every leg's config seed while the seam stayed
// off, which is neither world.
package seed
