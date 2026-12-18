package main

import (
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
)

// Result is one run, as stored in bench/results. Fields are only ever added.
type Result struct {
	Schema int       `json:"schema"`
	Kind   string    `json:"kind"` // "micro", "http-verify" or "revocation"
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
}

func newResult(kind, label string) (*Result, error) {
	root, err := repoRoot()
	if err != nil {
		return nil, err
	}
	commit, _ := run(root, "git", "rev-parse", "--short=12", "HEAD")
	status, _ := run(root, "git", "status", "--porcelain", "--untracked-files=no")
	goVersion, err := run(root, "go", "env", "GOVERSION")
	if err != nil {
		goVersion = runtime.Version()
	}
	return &Result{
		Schema:  1,
		Kind:    kind,
		Date:    time.Now().UTC().Truncate(time.Second),
		Label:   label,
		Commit:  commit,
		Dirty:   status != "",
		Machine: machine(),
		Go:      goVersion,
		Command: "katana-bench " + strings.Join(os.Args[1:], " "),
	}, nil
}

// save writes the result to dir as <date>-<kind>-<commit>.json and returns the path.
func (r *Result) save(dir string) (string, error) {
	if dir == "" {
		root, err := repoRoot()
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
			for line := range strings.Lines(string(data)) {
				if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
					m.CPU = strings.TrimSpace(v)
					break
				}
			}
		}
	}
	return m
}

func repoRoot() (string, error) {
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
