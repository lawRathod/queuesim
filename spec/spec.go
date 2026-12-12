// Package spec declares a queueing network as data, so several backends
// (operational bounds, product-form solvers, a CTMC, the simulator) can
// analyze the same model and cross-check each other.
//
// A Spec is the file format: JSON whose numbers may be written as "$name"
// references to Parameters. Resolve substitutes parameters, validates the
// network, solves the traffic equations, and returns a Resolved model that
// every backend reads. Stations and classes keep their order from the file,
// so no backend's output depends on Go map order.
package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Spec is a multiclass queueing network as written in a spec file.
type Spec struct {
	Name     string `json:"name"`
	TimeUnit string `json:"time_unit"` // "ms" or "s"
	// Parameters are named numbers that any Num may reference as "$name".
	// Resolve can override them without editing the file.
	Parameters map[string]float64 `json:"parameters,omitempty"`
	Classes    []Class            `json:"classes"`
	Stations   []Station          `json:"stations"`
	// Routing is keyed by class name.
	Routing map[string]Routing `json:"routing"`
}

// Class is a customer class. Exactly one of Arrival (open class) or
// Population (closed class) is set.
type Class struct {
	Name       string `json:"name"`
	Arrival    *Dist  `json:"arrival,omitempty"`
	Population *Num   `json:"population,omitempty"`
	// RefStation is where a closed class's cycle starts and ends; response
	// time and throughput for the class are measured there. Required for a
	// closed class.
	RefStation string `json:"ref_station,omitempty"`
}

// Disciplines a Station may declare.
const (
	FCFS     = "fcfs"
	PS       = "ps"
	LCFSPR   = "lcfs-pr"
	Priority = "priority"
)

// Station is a service center.
type Station struct {
	Name string `json:"name"`
	// Servers is the server count; 0 means infinite servers (a delay
	// station).
	Servers Num `json:"servers"`
	// Discipline is FCFS (the default), PS, LCFSPR or Priority.
	Discipline string `json:"discipline,omitempty"`
	// Capacity bounds the tasks at the station, waiting plus in service.
	// Arrivals beyond it are blocked and lost. Nil means unbounded.
	Capacity *Num `json:"capacity,omitempty"`
	// Service is keyed by class name.
	Service map[string]Dist `json:"service"`
	// Priority is keyed by class name; a lower value is served first.
	// Only valid with the Priority discipline.
	Priority map[string]int `json:"priority,omitempty"`
}

// Distribution kinds.
const (
	Exp       = "exp"
	Det       = "det"
	Erlang    = "erlang"
	HyperExp  = "hyperexp"
	Uniform   = "uniform"
	Lognormal = "lognormal"
)

// Dist is a time distribution in the spec's time unit. Every kind except
// Uniform sets exactly one of Mean or Rate (Rate = 1/Mean). Erlang also sets
// K; HyperExp (SCV > 1) and Lognormal set SCV, the squared coefficient of
// variation; Uniform sets Min and Max.
type Dist struct {
	Kind string `json:"dist"`
	Mean *Num   `json:"mean,omitempty"`
	Rate *Num   `json:"rate,omitempty"`
	K    int    `json:"k,omitempty"`
	SCV  *Num   `json:"scv,omitempty"`
	Min  *Num   `json:"min,omitempty"`
	Max  *Num   `json:"max,omitempty"`
}

// Routing maps a from-node ("source" or a station name) to to-nodes (a
// station name or "sink") with probabilities. Each row sums to 1.
type Routing map[string]map[string]Num

// Reserved routing node names.
const (
	Source = "source"
	Sink   = "sink"
)

// Num is a number, or a "$name" reference to a Spec parameter.
type Num struct {
	Value float64
	Param string // set for a reference; Value is then unused
}

// Lit returns a literal Num.
func Lit(v float64) Num { return Num{Value: v} }

// Ref returns a Num that references parameter name.
func Ref(name string) Num { return Num{Param: name} }

// UnmarshalJSON accepts a JSON number or a "$name" string.
func (n *Num) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if !strings.HasPrefix(s, "$") || len(s) == 1 {
			return fmt.Errorf("number reference %q must look like \"$name\"", s)
		}
		*n = Num{Param: s[1:]}
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("want a number or a \"$name\" reference, got %s", b)
	}
	*n = Num{Value: v}
	return nil
}

// MarshalJSON writes a reference as "$name" and a literal as a number.
func (n Num) MarshalJSON() ([]byte, error) {
	if n.Param != "" {
		return json.Marshal("$" + n.Param)
	}
	return json.Marshal(n.Value)
}

// Parse decodes a spec from JSON. Unknown fields are an error, so a typo in
// a field name fails instead of being silently ignored.
func Parse(r io.Reader) (*Spec, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("spec: trailing data after the spec object")
	}
	return &s, nil
}

// Load reads and parses a spec file.
func Load(path string) (*Spec, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("spec: %w", err)
	}
	defer f.Close()
	return Parse(f)
}
