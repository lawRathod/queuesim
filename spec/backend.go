package spec

// Backend analyzes a Resolved spec: operational bounds, a product-form
// solver, a CTMC, or the simulator.
type Backend interface {
	// Name identifies the backend in results and refusals.
	Name() string
	// Check returns why the backend cannot solve r; empty means it can.
	Check(r *Resolved) []Refusal
	// Solve analyzes r. Callers run Check first.
	Solve(r *Resolved, opt Options) (*Result, error)
}

// Refusal names the spec element a backend cannot handle and why, such as
// {"station db", "priority scheduling breaks product form"}.
type Refusal struct {
	Element string
	Reason  string
}

// Options tune a Solve call. Backends ignore fields that do not apply.
type Options struct {
	// Seed and Replications drive the simulator.
	Seed         int64
	Replications int
	// Confidence is the two-sided CI level; 0 means 0.95.
	Confidence float64
	// Horizon and Warmup are the simulator's run length and the initial
	// period it discards, in the spec's time unit. 0 picks a default.
	Horizon, Warmup float64
	// MaxStates caps a CTMC's state space; 0 means 1,000,000.
	MaxStates int
	// Truncation caps the tasks a CTMC holds at each unbounded station of
	// an open class; 0 means the CTMC refuses such a spec.
	Truncation int
}

// Kind says how a Result was obtained.
type Kind string

// Result kinds.
const (
	Exact    Kind = "exact"
	Bound    Kind = "bound"
	Estimate Kind = "estimate"
)

// Measure names.
const (
	Utilization = "utilization"
	Throughput  = "throughput"
	QueueLen    = "queue_len" // mean tasks at the station, waiting plus in service
	// ResponseTime is mean time per visit at a station. Network-wide
	// (Station ""), it is an open class's end-to-end time from arrival to
	// exit, or a closed class's time per cycle excluding delay stations
	// (think time), as in the interactive response time law R = N/X − Z.
	ResponseTime = "response_time"
	Blocking     = "blocking"
)

// Result is one backend's answer for a spec.
type Result struct {
	Backend  string
	Kind     Kind
	Measures []Measure
	// Notes carry caveats, such as truncated probability mass or a service
	// mean below the simulator's 10 ms floor.
	Notes []string
}

// Measure is one number for a station and class. Station or Class is ""
// for a network-wide or all-class value; utilization is always all-class.
// Lo and Hi are the bound interval or confidence interval, and Hi may be
// +Inf for a one-sided bound. Value is the exact value, the point estimate,
// or, for a bound, Lo; compare bounds by Lo and Hi.
type Measure struct {
	Station, Class string
	Name           string
	Value, Lo, Hi  float64
}
