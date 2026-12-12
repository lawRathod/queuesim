package analytic

import (
	"math"
	"strings"
	"testing"

	"github.com/lawRathod/queuesim/spec"
)

// mvaCentral is centralServer with disk2 exponential. The existing Erlang
// disk2 is outside the M/M/c product form and must be refused.
var mvaCentral = strings.Replace(centralServer,
	`{"dist": "erlang", "k": 2, "mean": 0.05}`,
	`{"dist": "exp", "mean": 0.05}`, 1)

// mvaMultiServer is one closed class at a two-server FCFS cpu, a one-server
// disk, and a delay station with demand 1.
const mvaMultiServer = `{
  "name": "multi-server", "time_unit": "s",
  "parameters": {"users": 10, "cpu_servers": 2, "cpu_mean": 0.4},
  "classes": [{"name": "job", "population": "$users", "ref_station": "term"}],
  "stations": [
    {"name": "term", "servers": 0, "service": {"job": {"dist": "exp", "mean": 1}}},
    {"name": "cpu", "servers": "$cpu_servers", "service": {"job": {"dist": "exp", "mean": "$cpu_mean"}}},
    {"name": "disk", "servers": 1, "service": {"job": {"dist": "exp", "mean": 0.18}}}
  ],
  "routing": {"job": {"term": {"cpu": 1}, "cpu": {"disk": 1}, "disk": {"term": 1}}}
}`

// mvaMulticlass has two closed classes sharing two single-server PS stations.
// Both classes visit each station once per Ref visit.
const mvaMulticlass = `{
  "name": "two-class-closed", "time_unit": "s",
  "parameters": {"pop_a": 2, "pop_b": 3},
  "classes": [
    {"name": "a", "population": "$pop_a", "ref_station": "s1"},
    {"name": "b", "population": "$pop_b", "ref_station": "s1"}
  ],
  "stations": [
    {"name": "s1", "servers": 1, "discipline": "ps", "service": {
      "a": {"dist": "exp", "mean": 0.1},
      "b": {"dist": "exp", "mean": 0.4}
    }},
    {"name": "s2", "servers": 1, "discipline": "ps", "service": {
      "a": {"dist": "exp", "mean": 0.3},
      "b": {"dist": "exp", "mean": 0.2}
    }}
  ],
  "routing": {
    "a": {"s1": {"s2": 1}, "s2": {"s1": 1}},
    "b": {"s1": {"s2": 1}, "s2": {"s1": 1}}
  }
}`

// mvaHuge has a population lattice of 4001² points, above the 10 million cap.
const mvaHuge = `{
  "name": "huge", "time_unit": "s",
  "classes": [
    {"name": "a", "population": 4000, "ref_station": "q"},
    {"name": "b", "population": 4000, "ref_station": "q"}
  ],
  "stations": [{"name": "q", "servers": 1, "discipline": "ps", "service": {
    "a": {"dist": "exp", "mean": 0.1},
    "b": {"dist": "exp", "mean": 0.2}
  }}],
  "routing": {"a": {"q": {"q": 1}}, "b": {"q": {"q": 1}}}
}`

// Closed variants isolate each refusal from the open-class refusal.
const mvaCapped = `{
  "name": "capped", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 1, "capacity": 2, "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"q": {"q": 1}}}
}`

const mvaPriority = `{
  "name": "prio", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 1, "discipline": "priority", "service": {"a": {"dist": "exp", "mean": 1}}, "priority": {"a": 1}}],
  "routing": {"a": {"q": {"q": 1}}}
}`

const mvaLCFS = `{
  "name": "lcfs", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 1, "discipline": "lcfs-pr", "service": {"a": {"dist": "exp", "mean": 1}}}],
  "routing": {"a": {"q": {"q": 1}}}
}`

const mvaPSTwoServers = `{
  "name": "ps2", "time_unit": "ms",
  "classes": [{"name": "a", "population": 2, "ref_station": "q"}],
  "stations": [{"name": "q", "servers": 2, "discipline": "ps", "service": {"a": {"dist": "exp", "mean": 0.5}}}],
  "routing": {"a": {"q": {"q": 1}}}
}`

const mvaTwoClassesTwoServers = `{
  "name": "two-class-two-server", "time_unit": "ms",
  "classes": [
    {"name": "a", "population": 2, "ref_station": "q"},
    {"name": "b", "population": 2, "ref_station": "q"}
  ],
  "stations": [{"name": "q", "servers": 2, "service": {
    "a": {"dist": "exp", "mean": 1},
    "b": {"dist": "exp", "mean": 1}
  }}],
  "routing": {"a": {"q": {"q": 1}}, "b": {"q": {"q": 1}}}
}`

func TestMVACentralServer(t *testing.T) {
	// The original centralServer's Erlang disk2 is FCFS, so MVA refuses it.
	erlang := mustResolve(t, centralServer, nil)
	refs := (MVA{}).Check(erlang)
	if len(refs) != 1 {
		t.Fatalf("Check = %+v, want one refusal", refs)
	}
	if refs[0].Element != "station disk2" {
		t.Errorf("Element = %q, want %q", refs[0].Element, "station disk2")
	}
	if !strings.Contains(refs[0].Reason, "exponential") {
		t.Errorf("Reason = %q, want it to mention exponential service", refs[0].Reason)
	}

	// N = 1: one task cycles through the delay and three stations, so
	// X = 1/(Z + D) = 1/5.53 and R = D = 0.53.
	r1 := mustResolve(t, mvaCentral, map[string]float64{"users": 1})
	res1 := mustSolve(t, MVA{}, r1)
	if res1.Kind != spec.Exact {
		t.Errorf("Kind = %q, want %q", res1.Kind, spec.Exact)
	}
	wantExact(t, find(t, res1, "", "user", spec.Throughput), 0.1808318264)
	wantExact(t, find(t, res1, "", "user", spec.ResponseTime), 0.53)
	wantExact(t, find(t, res1, "term", "user", spec.ResponseTime), 5)
	wantExact(t, find(t, res1, "term", "user", spec.QueueLen), 5*0.1808318264)

	// N = 20. Z = 5, D = 0.2 + 0.18 + 0.15 = 0.53.
	r20 := mustResolve(t, mvaCentral, nil)
	res20 := mustSolve(t, MVA{}, r20)
	wantExact(t, find(t, res20, "", "user", spec.Throughput), 3.2542490357)
	wantExact(t, find(t, res20, "", "user", spec.ResponseTime), 1.1458111475)
	wantExact(t, find(t, res20, "cpu", "user", spec.QueueLen), 1.5795249290)
	wantExact(t, find(t, res20, "disk1", "user", spec.QueueLen), 1.2591632826)
	wantExact(t, find(t, res20, "disk2", "user", spec.QueueLen), 0.8900666101)
	wantExact(t, find(t, res20, "cpu", "", spec.Utilization), 0.6508498071)
	wantExact(t, find(t, res20, "disk1", "", spec.Utilization), 0.5857648264)
	wantExact(t, find(t, res20, "disk2", "", spec.Utilization), 0.4881373553)

	wantOrder(t, res20, []measureKey{
		{"term", "user", spec.Throughput},
		{"term", "user", spec.QueueLen},
		{"term", "user", spec.ResponseTime},
		{"cpu", "", spec.Utilization},
		{"cpu", "user", spec.Throughput},
		{"cpu", "user", spec.QueueLen},
		{"cpu", "user", spec.ResponseTime},
		{"disk1", "", spec.Utilization},
		{"disk1", "user", spec.Throughput},
		{"disk1", "user", spec.QueueLen},
		{"disk1", "user", spec.ResponseTime},
		{"disk2", "", spec.Utilization},
		{"disk2", "user", spec.Throughput},
		{"disk2", "user", spec.QueueLen},
		{"disk2", "user", spec.ResponseTime},
		{"", "user", spec.ResponseTime},
		{"", "user", spec.Throughput},
	})

	// The response time law relates the network response time to X and Z.
	z := 5.0
	x := find(t, res20, "", "user", spec.Throughput).Value
	networkR := find(t, res20, "", "user", spec.ResponseTime).Value
	if got := 20/x - z; math.Abs(got-networkR) > 1e-9 {
		t.Errorf("20/X - Z = %.12g, want network R %.12g", got, networkR)
	}

	// N = 40.
	r40 := mustResolve(t, mvaCentral, map[string]float64{"users": 40})
	res40 := mustSolve(t, MVA{}, r40)
	wantExact(t, find(t, res40, "", "user", spec.Throughput), 4.7796656424)
	wantExact(t, find(t, res40, "", "user", spec.ResponseTime), 3.3687862274)
	wantExact(t, find(t, res40, "cpu", "user", spec.QueueLen), 8.8500816289)

	// Both populations sit inside the operational bounds.
	for _, tc := range []struct {
		r   *spec.Resolved
		res *spec.Result
	}{{r20, res20}, {r40, res40}} {
		bounds := mustSolve(t, Bounds{}, tc.r)
		for _, name := range []string{spec.ResponseTime, spec.Throughput} {
			m := find(t, tc.res, "", "user", name)
			lo := find(t, bounds, "", "user", name).Lo
			hi := find(t, bounds, "", "user", name).Hi
			if m.Value < lo || m.Value > hi {
				t.Errorf("N=%d %s = %v, outside bounds [%v, %v]",
					tc.r.Classes[0].Population, name, m.Value, lo, hi)
			}
		}
	}
}

func TestMVAMultiServer(t *testing.T) {
	r := mustResolve(t, mvaMultiServer, nil)
	res := mustSolve(t, MVA{}, r)

	wantExact(t, find(t, res, "", "job", spec.Throughput), 4.2765846302)
	wantExact(t, find(t, res, "", "job", spec.ResponseTime), 1.3383145348)
	wantExact(t, find(t, res, "cpu", "job", spec.QueueLen), 3.4580371662)
	wantExact(t, find(t, res, "disk", "job", spec.QueueLen), 2.2653782036)
	wantExact(t, find(t, res, "cpu", "job", spec.ResponseTime), 0.8085978567)
	wantExact(t, find(t, res, "disk", "job", spec.ResponseTime), 0.5297166780)
	wantExact(t, find(t, res, "cpu", "", spec.Utilization), 4.2765846302*0.4/2)
	wantExact(t, find(t, res, "disk", "", spec.Utilization), 4.2765846302*0.18)
	wantExact(t, find(t, res, "term", "job", spec.ResponseTime), 1)
	wantExact(t, find(t, res, "term", "job", spec.QueueLen), 4.2765846302)

	// Two servers with mean 0.4 carry the same demand as one server with
	// mean 0.2, but the load-dependent queue differs.
	one := mustResolve(t, mvaMultiServer, map[string]float64{"cpu_servers": 1, "cpu_mean": 0.2})
	oneRes := mustSolve(t, MVA{}, one)
	oneX := find(t, oneRes, "", "job", spec.Throughput).Value
	if math.Abs(oneX-4.2765846302) < 1e-6 {
		t.Errorf("one-server throughput %.12g equals the two-server value", oneX)
	}
	oneQueue := find(t, oneRes, "cpu", "job", spec.QueueLen).Value
	twoQueue := find(t, res, "cpu", "job", spec.QueueLen).Value
	if math.Abs(oneQueue-twoQueue) < 1e-6 {
		t.Errorf("one-server queue_len %.12g equals the two-server value", oneQueue)
	}
}

func TestMVAMulticlass(t *testing.T) {
	// Populations (2, 3). Each class visits both stations once per Ref visit.
	r := mustResolve(t, mvaMulticlass, nil)
	res := mustSolve(t, MVA{}, r)
	wantExact(t, find(t, res, "", "a", spec.Throughput), 1.8014184397)
	wantExact(t, find(t, res, "", "b", spec.Throughput), 1.7304964539)
	wantExact(t, find(t, res, "", "a", spec.ResponseTime), 1.1102362205)
	wantExact(t, find(t, res, "", "b", spec.ResponseTime), 1.7336065574)
	wantExact(t, find(t, res, "s1", "a", spec.ResponseTime), 0.3448818898)
	wantExact(t, find(t, res, "s2", "a", spec.ResponseTime), 0.7653543307)
	wantExact(t, find(t, res, "s1", "b", spec.ResponseTime), 1.0672131148)
	wantExact(t, find(t, res, "s2", "b", spec.ResponseTime), 0.6663934426)
	wantExact(t, find(t, res, "s1", "", spec.Utilization), 1.8014184397*0.1+1.7304964539*0.4)
	wantExact(t, find(t, res, "s2", "", spec.Utilization), 1.8014184397*0.3+1.7304964539*0.2)

	wantOrder(t, res, []measureKey{
		{"s1", "", spec.Utilization},
		{"s1", "a", spec.Throughput},
		{"s1", "a", spec.QueueLen},
		{"s1", "a", spec.ResponseTime},
		{"s1", "b", spec.Throughput},
		{"s1", "b", spec.QueueLen},
		{"s1", "b", spec.ResponseTime},
		{"s2", "", spec.Utilization},
		{"s2", "a", spec.Throughput},
		{"s2", "a", spec.QueueLen},
		{"s2", "a", spec.ResponseTime},
		{"s2", "b", spec.Throughput},
		{"s2", "b", spec.QueueLen},
		{"s2", "b", spec.ResponseTime},
		{"", "a", spec.ResponseTime},
		{"", "a", spec.Throughput},
		{"", "b", spec.ResponseTime},
		{"", "b", spec.Throughput},
	})

	// Populations (1, 1). With no delay station, N/X is the network R.
	r11 := mustResolve(t, mvaMulticlass, map[string]float64{"pop_a": 1, "pop_b": 1})
	res11 := mustSolve(t, MVA{}, r11)
	wantExact(t, find(t, res11, "", "a", spec.Throughput), 1.7647058824)
	wantExact(t, find(t, res11, "", "b", spec.Throughput), 1.1764705882)
	wantExact(t, find(t, res11, "", "a", spec.ResponseTime), 0.5666666667)
	wantExact(t, find(t, res11, "", "b", spec.ResponseTime), 0.85)
}

func TestMVALatticeGuard(t *testing.T) {
	r := mustResolve(t, mvaHuge, nil)
	if refs := (MVA{}).Check(r); len(refs) > 0 {
		t.Fatalf("Check = %+v, want no refusal", refs)
	}
	_, err := (MVA{}).Solve(r, spec.Options{})
	if err == nil {
		t.Fatal("Solve succeeded on a population lattice above the limit")
	}
	if !strings.Contains(err.Error(), "10 million") {
		t.Errorf("error = %q, want it to mention the 10 million point limit", err)
	}
}

func TestMVARefusals(t *testing.T) {
	cases := []struct {
		name, src, element, reason string
	}{
		{"open class", mm1, "class job", "closed"},
		{"capacity", mvaCapped, "station q", "finite capacity"},
		{"priority", mvaPriority, "station q", "priority"},
		{"LCFS-PR", mvaLCFS, "station q", "lcfs-pr"},
		{"PS with two servers", mvaPSTwoServers, "station q", "PS needs one server"},
		{"two classes at two servers", mvaTwoClassesTwoServers, "station q", "closed classes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mustResolve(t, tc.src, nil)
			refs := (MVA{}).Check(r)
			if len(refs) != 1 {
				t.Fatalf("Check = %+v, want one refusal", refs)
			}
			if refs[0].Element != tc.element {
				t.Errorf("Element = %q, want %q", refs[0].Element, tc.element)
			}
			if !strings.Contains(refs[0].Reason, tc.reason) {
				t.Errorf("Reason = %q, want it to contain %q", refs[0].Reason, tc.reason)
			}
		})
	}
}
