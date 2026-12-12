// Package analytic contains analytic backends for the declarative queueing
// spec. They read only *spec.Resolved, so they share its visit ratios, arrival
// rates, and demands, and they never convert the spec's time unit.
//
// Measures follow station and class order from the spec file. Utilization is a
// station-wide measure with Class ""; per-class measures carry the class name.
// Network measures carry Station "". For a bound, Value repeats Lo; the
// interval is the result.
package analytic

import (
	"fmt"
	"strings"

	"github.com/lawRathod/queuesim/spec"
)

// Bounds implements spec.Backend; Jackson asserts its own conformance.
var _ spec.Backend = Bounds{}

func exact(ms []spec.Measure, station, class, name string, v float64) []spec.Measure {
	return append(ms, spec.Measure{Station: station, Class: class, Name: name, Value: v, Lo: v, Hi: v})
}

func bound(ms []spec.Measure, station, class, name string, lo, hi float64) []spec.Measure {
	return append(ms, spec.Measure{Station: station, Class: class, Name: name, Value: lo, Lo: lo, Hi: hi})
}

func openLoad(r *spec.Resolved, s int) float64 {
	var load float64
	for c := range r.Classes {
		if r.Classes[c].Open {
			load += r.Classes[c].Lambda * r.Demand(c, s)
		}
	}
	return load
}

func refuse(backend string, refs []spec.Refusal) error {
	var b strings.Builder
	b.WriteString(backend)
	b.WriteString(": refuses ")
	for i, ref := range refs {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(ref.Element)
		b.WriteString(": ")
		b.WriteString(ref.Reason)
	}
	return fmt.Errorf("%s", b.String())
}
