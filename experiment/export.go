package experiment

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
)

// Manifest is the reproducibility record written next to the CSV exports.
type Manifest struct {
	RootSeed         int64          `json:"root_seed"`
	Seeds            []int64        `json:"seeds"`
	ReplicationCount int            `json:"replication_count"`
	Confidence       float64        `json:"confidence"`
	GoVersion        string         `json:"go_version"`
	ModulePath       string         `json:"module_path,omitempty"`
	ModuleVersion    string         `json:"module_version,omitempty"`
	VCSRevision      string         `json:"vcs_revision,omitempty"`
	VCSTime          string         `json:"vcs_time,omitempty"`
	VCSModified      string         `json:"vcs_modified,omitempty"`
	Parameters       map[string]any `json:"config,omitempty"`
}

// Manifest builds the reproducibility record for r, reading the Go version,
// module version, and VCS settings from runtime/debug.ReadBuildInfo.
func (r *Result) Manifest() Manifest {
	goVersion, modulePath, moduleVersion, revision, vcsTime, modified := buildInfo()
	return Manifest{
		RootSeed:         r.RootSeed,
		Seeds:            append([]int64(nil), r.Seeds...),
		ReplicationCount: len(r.Replications),
		Confidence:       r.Confidence,
		GoVersion:        goVersion,
		ModulePath:       modulePath,
		ModuleVersion:    moduleVersion,
		VCSRevision:      revision,
		VCSTime:          vcsTime,
		VCSModified:      modified,
		Parameters:       cloneParams(r.Parameters),
	}
}

// buildInfo extracts the build metadata available in this binary. Fields
// that a test binary or an unversioned build does not provide are left
// empty; GoVersion always has a value.
func buildInfo() (goVersion, modulePath, moduleVersion, revision, vcsTime, modified string) {
	goVersion = runtime.Version()
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return goVersion, "", "", "", "", ""
	}
	if info.GoVersion != "" {
		goVersion = info.GoVersion
	}
	modulePath = info.Main.Path
	moduleVersion = info.Main.Version
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.time":
			vcsTime = setting.Value
		case "vcs.modified":
			modified = setting.Value
		}
	}
	return goVersion, modulePath, moduleVersion, revision, vcsTime, modified
}

// WriteReplicationsCSV writes one row per replication in seed order:
// "seed" followed by one column per metric, sorted by metric name.
func (r *Result) WriteReplicationsCSV(w io.Writer) error {
	names := sortedMetricNames(r.Metrics)
	cw := csv.NewWriter(w)
	header := make([]string, 0, len(names)+1)
	header = append(header, "seed")
	header = append(header, names...)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, rep := range r.Replications {
		row := make([]string, 0, len(names)+1)
		row = append(row, strconv.FormatInt(rep.Seed, 10))
		for _, name := range names {
			row = append(row, formatFloat(rep.Metrics[name]))
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteSummaryCSV writes one row per metric, sorted by metric name, with the
// header "metric,mean,sd,ci_low,ci_high,n".
func (r *Result) WriteSummaryCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"metric", "mean", "sd", "ci_low", "ci_high", "n"}); err != nil {
		return err
	}
	summaries := append([]MetricSummary(nil), r.Metrics...)
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })
	for _, m := range summaries {
		row := []string{
			m.Name,
			formatFloat(m.Mean),
			formatFloat(m.SD),
			formatFloat(m.CILow),
			formatFloat(m.CIHigh),
			strconv.Itoa(m.N),
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteManifest writes the JSON manifest (indented, with a trailing
// newline). encoding/json sorts map keys, so caller parameter order never
// affects the bytes.
func (r *Result) WriteManifest(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r.Manifest())
}

// Export writes replications.csv, summary.csv, and manifest.json into dir,
// creating dir when it does not exist.
func (r *Result) Export(dir string) error {
	if dir == "" {
		return fmt.Errorf("experiment: empty export directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("experiment: create export directory: %w", err)
	}
	files := []struct {
		name  string
		write func(io.Writer) error
	}{
		{"replications.csv", r.WriteReplicationsCSV},
		{"summary.csv", r.WriteSummaryCSV},
		{"manifest.json", r.WriteManifest},
	}
	for _, file := range files {
		path := filepath.Join(dir, file.name)
		if err := writeFile(path, file.write); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, write func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("experiment: create %s: %w", path, err)
	}
	if err := write(f); err != nil {
		_ = f.Close()
		return fmt.Errorf("experiment: write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("experiment: close %s: %w", path, err)
	}
	return nil
}

func sortedMetricNames(metrics []MetricSummary) []string {
	names := make([]string, 0, len(metrics))
	for _, m := range metrics {
		names = append(names, m.Name)
	}
	sort.Strings(names)
	return names
}

// formatFloat uses the shortest representation that round-trips to the same
// float64, so emailed/committed CSVs do not lose precision.
func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}
