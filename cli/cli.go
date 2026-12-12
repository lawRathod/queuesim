// Package cli implements the queuesim command line: an interactive
// dashboard, a one-shot runner, a trace exporter, and the analyzer for
// declarative specs. Custom binaries import
// this package and call Main after registering their scenarios.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lawRathod/queuesim/internal/webui"
	"github.com/lawRathod/queuesim/lab"
)

// Version is overridden at build time:
// go build -ldflags "-X github.com/lawRathod/queuesim/cli.Version=v1.2.3" ./cmd/queuesim
var Version = "dev"

// Main runs the queuesim CLI. It reads os.Args and exits on error or when the
// serve command is stopped with a signal. Register custom scenarios before
// calling it.
func Main() {
	if len(os.Args) < 2 {
		serve(os.Args[1:])
		return
	}
	switch os.Args[1] {
	case "serve", "web":
		serve(os.Args[2:])
	case "list":
		list(os.Args[2:])
	case "run":
		run(os.Args[2:])
	case "export":
		export(os.Args[2:])
	case "analyze":
		analyzeCmd(os.Args[2:])
	case "version", "-version", "--version":
		fmt.Printf("queuesim %s (%s %s/%s)\n", Version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "queuesim: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `queuesim — deterministic queue-network models of distributed systems

usage:
  queuesim [serve] [-addr 127.0.0.1:8080] [-open]   start the interactive dashboard
  queuesim list                                     list scenarios
  queuesim run -scenario ID [-seed N] [-set k=v,...] [-json]
                                                    run once and print the summary
  queuesim export -scenario ID [-seed N] [-set k=v,...] [-o file]
                                                    write the full trace as JSON
  queuesim analyze SPEC.json [-set name=v,...] [-backends b,...] [-json]
                                                    solve a declarative spec with every
                                                    backend that accepts it and cross-check
  queuesim version

knobs are the scenario's keys, e.g. -set arrival_rate=20,pollers_act=1
`)
}

type serveOptions struct {
	addr string
	open bool
}

func serveFlags(opt *serveOptions) *flag.FlagSet {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	fs.StringVar(&opt.addr, "addr", "127.0.0.1:8080", "listen address")
	fs.BoolVar(&opt.open, "open", false, "open the dashboard in a browser")
	return fs
}

func serve(args []string) {
	var opt serveOptions
	fs := serveFlags(&opt)
	fs.Parse(args)

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	handler := webui.New(webui.Options{Version: Version, Logger: logger})
	srv := &http.Server{
		Addr:              opt.addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	url := "http://" + displayAddr(opt.addr)
	fmt.Printf("\n  queuesim %s\n  dashboard  %s\n  scenarios  %s/api/scenarios\n\n  Ctrl-C to stop\n\n",
		Version, url, url)
	if opt.open {
		openBrowser(url)
	}

	ln, err := net.Listen("tcp", opt.addr)
	if err != nil {
		fatal(err)
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "shutdown:", err)
	}
}

func displayAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func listFlags() *flag.FlagSet {
	return flag.NewFlagSet("list", flag.ExitOnError)
}

func list(args []string) {
	fs := listFlags()
	fs.Parse(args)
	group := ""
	for _, sc := range lab.Catalog() {
		if sc.Group != group {
			group = sc.Group
			fmt.Printf("\n%s\n", group)
		}
		fmt.Printf("  %-16s %s\n", sc.ID, sc.Title)
		fmt.Printf("  %-16s %s\n", "", sc.Subtitle)
	}
	fmt.Println()
}

type runOptions struct {
	scenario string
	seed     int64
	knobs    string
	asJSON   bool
}

func runFlags(opt *runOptions) *flag.FlagSet {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	fs.StringVar(&opt.scenario, "scenario", "", "scenario id (see: queuesim list)")
	fs.Int64Var(&opt.seed, "seed", -1, "RNG seed (default: the scenario's seed)")
	fs.StringVar(&opt.knobs, "set", "", "comma-separated knob overrides, e.g. arrival_rate=20,pollers_act=1")
	fs.BoolVar(&opt.asJSON, "json", false, "print the full run as JSON")
	return fs
}

func run(args []string) {
	var opt runOptions
	fs := runFlags(&opt)
	fs.Parse(args)

	res := execute(opt.scenario, opt.seed, opt.knobs)
	if opt.asJSON {
		out, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			fatal(err)
		}
		fmt.Println(string(out))
		return
	}
	printSummary(res)
}

type exportOptions struct {
	scenario string
	seed     int64
	knobs    string
	out      string
}

func exportFlags(opt *exportOptions) *flag.FlagSet {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	fs.StringVar(&opt.scenario, "scenario", "", "scenario id (see: queuesim list)")
	fs.Int64Var(&opt.seed, "seed", -1, "RNG seed (default: the scenario's seed)")
	fs.StringVar(&opt.knobs, "set", "", "comma-separated knob overrides")
	fs.StringVar(&opt.out, "o", "", "output file (default: stdout)")
	return fs
}

func export(args []string) {
	var opt exportOptions
	fs := exportFlags(&opt)
	fs.Parse(args)

	res := execute(opt.scenario, opt.seed, opt.knobs)
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fatal(err)
	}
	if opt.out == "" {
		fmt.Println(string(data))
		return
	}
	if err := os.WriteFile(opt.out, append(data, '\n'), 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", opt.out, len(data))
}

func execute(scenario string, seed int64, knobSpec string) *lab.Run {
	if scenario == "" {
		fatal(errors.New("-scenario is required (see: queuesim list)"))
	}
	req := lab.Request{Scenario: scenario, Knobs: map[string]float64{}}
	if seed >= 0 {
		req.Seed = &seed
	}
	vals, err := parseKnobs(knobSpec)
	if err != nil {
		fatal(err)
	}
	req.Knobs = vals
	res, err := lab.Execute(req)
	if err != nil {
		fatal(err)
	}
	return res
}

func parseKnobs(spec string) (map[string]float64, error) {
	out := map[string]float64{}
	if strings.TrimSpace(spec) == "" {
		return out, nil
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return nil, fmt.Errorf("bad knob %q (want key=value)", part)
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return nil, fmt.Errorf("bad value for %q: %w", k, err)
		}
		out[strings.TrimSpace(k)] = f
	}
	return out, nil
}

func printSummary(r *lab.Run) {
	fmt.Printf("\n%s  (%s, seed %d)\n", r.Scenario, r.Model, r.Seed)
	fmt.Printf("%s\n\n", strings.Repeat("-", 58))
	for _, m := range r.Metrics {
		unit := ""
		if m.Unit != "" {
			unit = " " + m.Unit
		}
		fmt.Printf("  %-28s %12s%s\n", m.Label, fmtNum(m.Value, m.Precision), unit)
	}
	for _, p := range r.Percentiles {
		fmt.Printf("\n  %s (n=%d)\n", p.Label, p.Count)
		fmt.Printf("    p50 %-8s p90 %-8s p99 %-8s max %s\n",
			ms(p.P50Ms), ms(p.P90Ms), ms(p.P99Ms), ms(p.MaxMs))
	}
	fmt.Printf("\n  digest  %s\n", r.Digest)
	fmt.Printf("  wall    %d ms · %d timeline samples · %d ms simulated\n\n", r.WallMs, len(r.T), r.SimEndMs)
}

func fmtNum(v float64, precision int) string {
	if precision == 2 {
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
	if precision == 1 {
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

func ms(v int64) string {
	if v >= 1000 {
		return strconv.FormatFloat(float64(v)/1000, 'f', 2, 64) + "s"
	}
	return strconv.FormatInt(v, 10) + "ms"
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "queuesim:", err)
	os.Exit(1)
}
