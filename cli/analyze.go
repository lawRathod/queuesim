package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/lawRathod/queuesim/spec"
	"github.com/lawRathod/queuesim/spec/analyze"
)

type analyzeOptions struct {
	set        string
	only       string
	seed       int64
	reps       int
	confidence float64
	horizon    float64
	warmup     float64
	truncation int
	maxStates  int
	tol        float64
	asJSON     bool
}

func analyzeFlags(opt *analyzeOptions) *flag.FlagSet {
	fs := flag.NewFlagSet("analyze", flag.ExitOnError)
	fs.StringVar(&opt.set, "set", "", "comma-separated parameter overrides, e.g. rate=0.01,app_servers=3")
	fs.StringVar(&opt.only, "backends", "", "comma-separated backends to run (default: all)")
	fs.Int64Var(&opt.seed, "seed", 1, "simulation root seed")
	fs.IntVar(&opt.reps, "reps", 0, "simulation replications (default 30)")
	fs.Float64Var(&opt.confidence, "confidence", 0, "simulation confidence level (default 0.95); raise it when comparing many measures")
	fs.Float64Var(&opt.horizon, "horizon", 0, "simulation horizon in the spec's time unit (default: about 20,000 completions)")
	fs.Float64Var(&opt.warmup, "warmup", 0, "simulation warm-up in the spec's time unit (default: horizon/10)")
	fs.IntVar(&opt.truncation, "truncation", 0, "CTMC cap on tasks at each unbounded open station (default: refuse such specs)")
	fs.IntVar(&opt.maxStates, "max-states", 0, "CTMC state-space cap (default 1,000,000)")
	fs.Float64Var(&opt.tol, "tol", analyze.DefaultTolerance, "relative tolerance for exact comparisons")
	fs.BoolVar(&opt.asJSON, "json", false, "print the report as JSON")
	return fs
}

func analyzeCmd(args []string) {
	var opt analyzeOptions
	fs := analyzeFlags(&opt)
	path, err := specPath(fs, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "queuesim analyze:", err)
		fmt.Fprintln(os.Stderr, "usage: queuesim analyze SPEC.json [flags]")
		os.Exit(2)
	}

	s, err := spec.Load(path)
	if err != nil {
		fatal(err)
	}
	overrides, err := parseKnobs(opt.set)
	if err != nil {
		fatal(err)
	}
	r, err := spec.Resolve(s, overrides)
	if err != nil {
		fatal(err)
	}
	backends, err := pickBackends(opt.only)
	if err != nil {
		fatal(err)
	}
	rep := analyze.Run(r, backends, spec.Options{
		Seed: opt.seed, Replications: opt.reps, Confidence: opt.confidence, Horizon: opt.horizon, Warmup: opt.warmup,
		Truncation: opt.truncation, MaxStates: opt.maxStates,
	}, opt.tol)

	if opt.asJSON {
		out, err := json.MarshalIndent(reportJSON(r, rep), "", "  ")
		if err != nil {
			fatal(err)
		}
		fmt.Println(string(out))
	} else {
		printReport(os.Stdout, r, rep)
	}
	if len(rep.Flags) > 0 {
		os.Exit(1)
	}
}

// specPath takes the spec file from before or after the flags, so both
// "analyze web.json -set rate=1" and "analyze -set rate=1 web.json" work.
func specPath(fs *flag.FlagSet, args []string) (string, error) {
	var path string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		path, args = args[0], args[1:]
	}
	fs.Parse(args)
	rest := fs.Args()
	if path == "" && len(rest) > 0 {
		path, rest = rest[0], rest[1:]
	}
	if path == "" {
		return "", errors.New("a spec file is required")
	}
	if len(rest) > 0 {
		return "", fmt.Errorf("unexpected arguments %q", rest)
	}
	return path, nil
}

func pickBackends(list string) ([]spec.Backend, error) {
	all := analyze.Backends()
	if strings.TrimSpace(list) == "" {
		return all, nil
	}
	byName := make(map[string]spec.Backend, len(all))
	var names []string
	for _, b := range all {
		byName[b.Name()] = b
		names = append(names, b.Name())
	}
	var out []spec.Backend
	for _, name := range strings.Split(list, ",") {
		b, ok := byName[strings.TrimSpace(name)]
		if !ok {
			return nil, fmt.Errorf("unknown backend %q (want %s)", name, strings.Join(names, ", "))
		}
		out = append(out, b)
	}
	return out, nil
}

type rowKey struct{ station, class, name string }

// rows lists every measure any result reports: stations in spec order, then
// network measures, each in order of first appearance.
func rows(r *spec.Resolved, rep *analyze.Report) []rowKey {
	pos := map[string]int{"": len(r.Stations)}
	for i, st := range r.Stations {
		pos[st.Name] = i
	}
	out := appearance(rep)
	sort.SliceStable(out, func(i, j int) bool { return pos[out[i].station] < pos[out[j].station] })
	return out
}

func appearance(rep *analyze.Report) []rowKey {
	seen := map[rowKey]bool{}
	var out []rowKey
	for _, res := range rep.Results {
		for _, m := range res.Measures {
			k := rowKey{m.Station, m.Class, m.Name}
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

func printReport(w io.Writer, r *spec.Resolved, rep *analyze.Report) {
	fmt.Fprintf(w, "\n%s  (times in %s)\n\n", r.Name, r.TimeUnit)
	if len(rep.Results) > 0 {
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprint(tw, "station\tclass\tmeasure")
		for _, res := range rep.Results {
			fmt.Fprintf(tw, "\t%s (%s)", res.Backend, res.Kind)
		}
		fmt.Fprintln(tw)
		for _, k := range rows(r, rep) {
			station, class := k.station, k.class
			if station == "" {
				station = "network"
			}
			if class == "" {
				class = "all"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s", station, class, k.name)
			for _, res := range rep.Results {
				fmt.Fprintf(tw, "\t%s", cell(res, k))
			}
			fmt.Fprintln(tw)
		}
		tw.Flush()
	}

	fmt.Fprintf(w, "\ncross-checks: %d comparisons, %d flagged\n", rep.Comparisons, len(rep.Flags))
	for _, f := range rep.Flags {
		where := f.Station
		if where == "" {
			where = "network"
		}
		if f.Class != "" {
			where += "/" + f.Class
		}
		fmt.Fprintf(w, "  FLAG %s %s: %s %s vs %s %s\n", where, f.Measure,
			f.A.Backend, sideText(f.A), f.B.Backend, sideText(f.B))
	}
	for _, res := range rep.Results {
		for _, n := range res.Notes {
			fmt.Fprintf(w, "note (%s): %s\n", res.Backend, n)
		}
	}
	if len(rep.Skipped) > 0 {
		fmt.Fprintln(w, "\nnot run:")
		for _, s := range rep.Skipped {
			if s.Err != nil {
				fmt.Fprintf(w, "  %s: %v\n", s.Backend, s.Err)
				continue
			}
			for _, ref := range s.Refusals {
				fmt.Fprintf(w, "  %s: %s: %s\n", s.Backend, ref.Element, ref.Reason)
			}
		}
	}
	fmt.Fprintln(w)
}

func cell(res *spec.Result, k rowKey) string {
	for _, m := range res.Measures {
		if m.Station == k.station && m.Class == k.class && m.Name == k.name {
			return sideText(analyze.Side{Backend: res.Backend, Kind: res.Kind, Value: m.Value, Lo: m.Lo, Hi: m.Hi})
		}
	}
	return "-"
}

func sideText(s analyze.Side) string {
	switch {
	case s.Kind == spec.Exact || s.Lo == s.Hi:
		return num(s.Value)
	case s.Kind == spec.Bound:
		return "[" + num(s.Lo) + ", " + num(s.Hi) + "]"
	}
	return num(s.Value) + " ±" + num((s.Hi-s.Lo)/2)
}

func num(v float64) string {
	if math.IsInf(v, 1) {
		return "∞"
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}

// JSON cannot hold infinities, so an unbounded interval end is null.
type jsonNum float64

func (n jsonNum) MarshalJSON() ([]byte, error) {
	if math.IsInf(float64(n), 0) || math.IsNaN(float64(n)) {
		return []byte("null"), nil
	}
	return json.Marshal(float64(n))
}

type jsonMeasure struct {
	Station string  `json:"station,omitempty"`
	Class   string  `json:"class,omitempty"`
	Name    string  `json:"name"`
	Value   jsonNum `json:"value"`
	Lo      jsonNum `json:"lo"`
	Hi      jsonNum `json:"hi"`
}

type jsonResult struct {
	Backend  string        `json:"backend"`
	Kind     spec.Kind     `json:"kind"`
	Measures []jsonMeasure `json:"measures"`
	Notes    []string      `json:"notes,omitempty"`
}

type jsonSkip struct {
	Backend  string         `json:"backend"`
	Refusals []spec.Refusal `json:"refusals,omitempty"`
	Error    string         `json:"error,omitempty"`
}

type jsonFlag struct {
	Station string     `json:"station,omitempty"`
	Class   string     `json:"class,omitempty"`
	Measure string     `json:"measure"`
	A       jsonResult `json:"a"`
	B       jsonResult `json:"b"`
}

type jsonReport struct {
	Spec        string             `json:"spec"`
	TimeUnit    string             `json:"time_unit"`
	Params      map[string]float64 `json:"parameters,omitempty"`
	Results     []jsonResult       `json:"results"`
	Skipped     []jsonSkip         `json:"skipped,omitempty"`
	Comparisons int                `json:"comparisons"`
	Flags       []jsonFlag         `json:"flags"`
}

func reportJSON(r *spec.Resolved, rep *analyze.Report) jsonReport {
	out := jsonReport{Spec: r.Name, TimeUnit: r.TimeUnit, Params: r.Params, Comparisons: rep.Comparisons, Flags: []jsonFlag{}}
	for _, res := range rep.Results {
		jr := jsonResult{Backend: res.Backend, Kind: res.Kind, Notes: res.Notes}
		for _, m := range res.Measures {
			jr.Measures = append(jr.Measures, jsonMeasure{m.Station, m.Class, m.Name, jsonNum(m.Value), jsonNum(m.Lo), jsonNum(m.Hi)})
		}
		out.Results = append(out.Results, jr)
	}
	for _, s := range rep.Skipped {
		js := jsonSkip{Backend: s.Backend, Refusals: s.Refusals}
		if s.Err != nil {
			js.Error = s.Err.Error()
		}
		out.Skipped = append(out.Skipped, js)
	}
	side := func(s analyze.Side, f analyze.Flag) jsonResult {
		return jsonResult{Backend: s.Backend, Kind: s.Kind, Measures: []jsonMeasure{{f.Station, f.Class, f.Measure, jsonNum(s.Value), jsonNum(s.Lo), jsonNum(s.Hi)}}}
	}
	for _, f := range rep.Flags {
		out.Flags = append(out.Flags, jsonFlag{f.Station, f.Class, f.Measure, side(f.A, f), side(f.B, f)})
	}
	return out
}
