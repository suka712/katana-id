// Package benchfmt is the format of a benchmark result file in bench/results,
// shared by katana-bench and the benchmarks that live in modules of their own
// (bench/policy, which needs OPA). Fields are only ever added.
package benchfmt

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
)

// Result is one run, as stored in bench/results. Fields are only ever added.
type Result struct {
	Schema int       `json:"schema"`
	Kind   string    `json:"kind"` // "micro", "http-verify", "revocation", "policy" or "audit"
	Date   time.Time `json:"date"`
	// Label is "dev-only" unless the run was on the reference machines.
	Label   string  `json:"label"`
	Commit  string  `json:"commit"`
	Dirty   bool    `json:"dirty"` // uncommitted changes when it ran
	Machine Machine `json:"machine"`
	Go      string  `json:"go"`
	Command string  `json:"command"`

	Micro      []Micro          `json:"micro,omitempty"`
	HTTP       *HTTPStats       `json:"http,omitempty"`
	Revocation *RevocationStats `json:"revocation,omitempty"`
	Policy     *PolicyStats     `json:"policy,omitempty"`
	Audit      *AuditStats      `json:"audit,omitempty"`
}

type Machine struct {
	OS       string  `json:"os"`
	Arch     string  `json:"arch"`
	CPU      string  `json:"cpu"`
	Cores    int     `json:"cores"`
	MemoryGB float64 `json:"memory_gb,omitempty"`
	Instance string  `json:"instance,omitempty"` // cloud instance type, for headline runs
	Region   string  `json:"region,omitempty"`
	Notes    string  `json:"notes,omitempty"`
	// PricePerHour is the instance type's on-demand price in US dollars, for
	// headline runs: the cost per billion checks is worked out from it.
	PricePerHour float64 `json:"price_per_hour_usd,omitempty"`
}

// The machine a headline run is on, as infra/bench/headline.sh sets it.
const (
	EnvInstance = "KATANA_BENCH_INSTANCE"   // e.g. c7g.2xlarge
	EnvRegion   = "KATANA_BENCH_REGION"     // e.g. ap-southeast-1
	EnvPrice    = "KATANA_BENCH_PRICE_HOUR" // on-demand USD an hour, e.g. 0.3264
)

// New starts a result for a run of this kind, on this machine and commit.
func New(kind, label string) (*Result, error) {
	root, err := RepoRoot()
	if err != nil {
		return nil, err
	}
	commit, _ := run(root, "git", "rev-parse", "--short=12", "HEAD")
	status, _ := run(root, "git", "status", "--porcelain", "--untracked-files=no")
	goVersion, err := run(root, "go", "env", "GOVERSION")
	if err != nil {
		goVersion = runtime.Version()
	}
	m := machine()
	switch label {
	case "dev-only":
	case "headline":
		if m.Instance == "" {
			return nil, fmt.Errorf(`"headline" is only for runs on the reference machines, which set $%s (infra/bench/headline.sh does)`, EnvInstance)
		}
	default:
		return nil, fmt.Errorf(`label %q: use "dev-only", or "headline" on the reference machines`, label)
	}
	return &Result{
		Schema:  1,
		Kind:    kind,
		Date:    time.Now().UTC().Truncate(time.Second),
		Label:   label,
		Commit:  commit,
		Dirty:   status != "",
		Machine: m,
		Go:      goVersion,
		Command: "katana-bench " + strings.Join(os.Args[1:], " "),
	}, nil
}

// Save writes the result to dir as <date>-<kind>-<commit>.json and returns the path.
func (r *Result) Save(dir string) (string, error) {
	if dir == "" {
		root, err := RepoRoot()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(root, "bench", "results")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	// Two runs in one minute get -2, -3...: a result is never overwritten.
	base := fmt.Sprintf("%s-%s-%s", r.Date.Format("2006-01-02T1504Z"), r.Kind, r.Commit)
	for n := 1; ; n++ {
		name := base + ".json"
		if n > 1 {
			name = fmt.Sprintf("%s-%d.json", base, n)
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(append(data, '\n'))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return path, err
	}
}

func machine() Machine {
	m := Machine{OS: runtime.GOOS, Arch: runtime.GOARCH, Cores: runtime.NumCPU()}
	switch runtime.GOOS {
	case "darwin":
		m.CPU, _ = run("", "sysctl", "-n", "machdep.cpu.brand_string")
		if b, err := run("", "sysctl", "-n", "hw.memsize"); err == nil {
			n, _ := strconv.ParseFloat(b, 64)
			m.MemoryGB = n / (1 << 30)
		}
		perf, _ := run("", "sysctl", "-n", "hw.perflevel0.physicalcpu")
		eff, _ := run("", "sysctl", "-n", "hw.perflevel1.physicalcpu")
		if perf != "" && eff != "" {
			m.Notes = perf + " performance + " + eff + " efficiency cores"
		}
	case "linux":
		if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			m.CPU = field(string(data), "model name")
		}
		if m.CPU == "" { // ARM: /proc/cpuinfo names no model, lscpu does (Neoverse-V1)
			if out, err := run("", "lscpu"); err == nil {
				m.CPU = cmp.Or(field(out, "Model name"), field(out, "Vendor ID")) // a VM may say only its vendor
			}
		}
		if data, err := os.ReadFile("/proc/meminfo"); err == nil {
			kb, _ := strconv.ParseFloat(strings.TrimSuffix(field(string(data), "MemTotal"), " kB"), 64)
			m.MemoryGB = kb / (1 << 20)
		}
	}
	m.Instance, m.Region = os.Getenv(EnvInstance), os.Getenv(EnvRegion)
	m.PricePerHour, _ = strconv.ParseFloat(os.Getenv(EnvPrice), 64)
	return m
}

// field is the value of the first "key: value" line with this key.
func field(text, key string) string {
	for line := range strings.Lines(text) {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// CostPerBillion is what a billion operations cost at perSecond on a machine
// with this hourly price: the price of the hours they take.
func CostPerBillion(pricePerHour, perSecond float64) float64 {
	if pricePerHour <= 0 || perSecond <= 0 {
		return 0
	}
	return pricePerHour * 1e9 / perSecond / 3600
}

// RepoRoot is the top of the katana-id checkout.
func RepoRoot() (string, error) {
	root, err := run("", "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("run katana-bench inside the katana-id repo: %w", err)
	}
	return root, nil
}

func run(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// Micro is one Go benchmark over all its runs.
type Micro struct {
	Name    string    `json:"name"`
	Procs   int       `json:"procs"` // GOMAXPROCS: the benchmarks run on every core
	Runs    int       `json:"runs"`
	NsPerOp []float64 `json:"ns_per_op"` // every run, as measured
	// MedianNsPerOp is wall time per operation with all cores busy, so
	// 1e9 / MedianNsPerOp is the throughput of the whole machine.
	MedianNsPerOp float64 `json:"median_ns_per_op"`
	PerSecond     float64 `json:"per_second"`
	AllocsPerOp   float64 `json:"allocs_per_op"`
}

type HTTPStats struct {
	URL        string  `json:"url"`
	TargetRate int     `json:"target_rate"` // requests per second, fixed (open loop)
	Duration   string  `json:"duration"`
	Warmup     string  `json:"warmup"`
	Tokens     int     `json:"tokens"`
	Workers    int     `json:"workers"`
	Sent       int64   `json:"sent"`
	OK         int64   `json:"ok"`
	Failed     int64   `json:"failed"`
	Achieved   float64 `json:"achieved_rate"`
	// Latency is measured from when a request was due, not when it was sent,
	// so a stalled server shows up as latency instead of hiding as fewer requests.
	LatencyUS LatencySummary `json:"latency_us"`
	// The two parts of that latency: how late the generator handed a request
	// to a worker (high means the generator, not the server, fell behind and
	// the run says little), and how long the server took once it was sent.
	SendLagUS LatencySummary   `json:"send_lag_us"`
	ServiceUS LatencySummary   `json:"service_us"`
	Statuses  map[string]int64 `json:"statuses"`
	// Histogram is the raw HDR histogram in microseconds, V2 compressed and
	// base64-encoded (the HdrHistogram log format), for anyone to re-read.
	Histogram string `json:"histogram"`
	Note      string `json:"note,omitempty"`
}

type RevocationStats struct {
	Verifiers   int    `json:"verifiers"`
	Revocations int    `json:"revocations"`
	Rate        int    `json:"rate"` // revocations per second, fixed (open loop)
	Bus         string `json:"bus"`
	// Every (revocation, verifier) pair should report a refusal.
	Expected   int `json:"expected"`
	Missing    int `json:"missing"`     // never reported
	NotRefused int `json:"not_refused"` // reported, but the token still passed
	// PerVerifierUS: from when a revocation was due to go on the bus until one
	// verifier refused its token, for every (revocation, verifier) pair.
	PerVerifierUS LatencySummary `json:"per_verifier_us"`
	// FleetUS: until the last of the verifiers refused it, per revocation.
	FleetUS LatencySummary `json:"fleet_us"`
	// Raw HDR histograms (µs), V2 compressed, base64.
	PerVerifierHistogram string `json:"per_verifier_histogram"`
	FleetHistogram       string `json:"fleet_histogram"`
	Note                 string `json:"note,omitempty"`
}

// AuditStats is one run of audit events from emitters, through the stream,
// into ClickHouse.
type AuditStats struct {
	Rate       int    `json:"rate"` // events per second asked for, open loop
	Duration   string `json:"duration"`
	Emitters   int    `json:"emitters"`   // emitter processes, sharing the rate
	ClickHouse string `json:"clickhouse"` // server version, and where it ran
	Bus        string `json:"bus"`
	// IngestAfter: the ingester started only once sending was done, so the
	// run measures how fast it drains a backlog (Unique over DrainSeconds),
	// and the lag is mostly waiting.
	IngestAfter bool `json:"ingest_after,omitempty"`
	// Counts. Lost is Sent minus Unique: every event handed to an emitter
	// should be stored exactly once.
	Sent       uint64 `json:"sent"`       // events handed to Emit
	Dropped    uint64 `json:"dropped"`    // dropped by emitters, queue full
	Stored     uint64 `json:"stored"`     // rows in ClickHouse
	Unique     uint64 `json:"unique"`     // distinct (node, seq) among them
	Lost       uint64 `json:"lost"`       // sent but not stored
	Duplicates uint64 `json:"duplicates"` // stored more than once
	// SendSeconds is how long the emitters took to hand over every event
	// (Duration if they kept up); DrainSeconds how long after that until
	// ClickHouse had them all.
	SendSeconds  float64 `json:"send_seconds"`
	DrainSeconds float64 `json:"drain_seconds"`
	// SentPerSecond is Sent over SendSeconds; StoredPerSecond is Unique over
	// the time from the first event sent until the last one stored.
	SentPerSecond   float64 `json:"sent_per_second"`
	StoredPerSecond float64 `json:"stored_per_second"`
	// BacklogPeakBytes is the most the stream held waiting for ClickHouse.
	BacklogPeakBytes uint64 `json:"backlog_peak_bytes"`
	// LagUS: from Emit until the row was in ClickHouse, per event (ClickHouse
	// t-digest quantiles; its clock against the emitters').
	LagUS LatencySummary `json:"lag_us"`
	// EmitNS: the cost of one Emit call, every 64th timed.
	EmitNS        LatencySummary `json:"emit_ns"`
	EmitHistogram string         `json:"emit_histogram"`
	Note          string         `json:"note,omitempty"`
}

// PolicyStats compares policy engines on the same rules and inputs.
type PolicyStats struct {
	Rules    int           `json:"rules"`    // rules in the policy file
	Inputs   int           `json:"inputs"`   // distinct inputs, used in turn
	Allowed  float64       `json:"allowed"`  // share of the inputs allowed
	Duration string        `json:"duration"` // per engine and phase
	Engines  []EngineStats `json:"engines"`
	Note     string        `json:"note,omitempty"`
}

// EngineStats is one engine's run.
type EngineStats struct {
	Name string `json:"name"`
	// LatencyNS is per decision on one goroutine, timed one by one, so it
	// includes reading the clock twice (tens of ns).
	LatencyNS LatencySummary `json:"latency_ns"`
	// PerSecond is decisions a second with every core deciding, timed in bulk.
	PerSecond float64 `json:"per_second"`
	// Histogram is the raw HDR histogram (ns), V2 compressed, base64.
	Histogram string `json:"histogram"`
}

type LatencySummary struct {
	P50  int64   `json:"p50"`
	P90  int64   `json:"p90"`
	P99  int64   `json:"p99"`
	P999 int64   `json:"p99_9"`
	Max  int64   `json:"max"`
	Mean float64 `json:"mean"`
}

// Summarize reads the usual quantiles off a histogram.
func Summarize(h *hdrhistogram.Histogram) LatencySummary {
	return LatencySummary{
		P50: h.ValueAtQuantile(50), P90: h.ValueAtQuantile(90), P99: h.ValueAtQuantile(99),
		P999: h.ValueAtQuantile(99.9), Max: h.Max(), Mean: h.Mean(),
	}
}
