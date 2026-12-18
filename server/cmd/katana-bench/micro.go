package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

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

const defaultBench = "^Benchmark(VerifyCached|VerifyCold|Issue)$"

func microCmd(args []string) error {
	fs := flag.NewFlagSet("micro", flag.ExitOnError)
	count := fs.Int("count", 10, "runs per benchmark; the median is reported")
	benchtime := fs.String("benchtime", "1s", "go test -benchtime")
	bench := fs.String("bench", defaultBench, "go test -bench")
	label := fs.String("label", "dev-only", `"dev-only", or "headline" on the reference machines`)
	out := fs.String("out", "", "results directory (default <repo>/bench/results)")
	fs.Parse(args)

	root, err := repoRoot()
	if err != nil {
		return err
	}
	goArgs := []string{"test", "-run", "^$", "-bench", *bench, "-benchmem", "-count", strconv.Itoa(*count), "-benchtime", *benchtime, "./agenttoken"}
	cmd := exec.Command("go", goArgs...)
	cmd.Dir = filepath.Join(root, "server")
	var buf bytes.Buffer
	cmd.Stdout = io.MultiWriter(os.Stdout, &buf)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go test: %w", err)
	}

	res, err := newResult("micro", *label)
	if err != nil {
		return err
	}
	res.Command += "  (runs: go " + strings.Join(goArgs, " ") + ", in server/)"
	for _, b := range parseBench(&buf) {
		res.Micro = append(res.Micro, b)
	}
	if len(res.Micro) == 0 {
		return fmt.Errorf("no benchmark results in the go test output")
	}
	path, err := res.save(*out)
	if err != nil {
		return err
	}
	for _, m := range res.Micro {
		fmt.Printf("%-16s median %10.1f ns/op  %14s/s  (%d runs on %d procs)\n", m.Name, m.MedianNsPerOp, human(m.PerSecond), m.Runs, m.Procs)
	}
	fmt.Println("wrote", path)
	return nil
}

// parseBench reads `go test -bench` output into one Micro per benchmark, in
// the order they first appear.
func parseBench(r io.Reader) []Micro {
	byName := map[string]*Micro{}
	var order []string
	allocs := map[string][]float64{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || !strings.HasPrefix(f[0], "Benchmark") {
			continue
		}
		name, procs := f[0], 1
		if i := strings.LastIndexByte(name, '-'); i > 0 {
			if n, err := strconv.Atoi(name[i+1:]); err == nil {
				name, procs = name[:i], n
			}
		}
		name = strings.TrimPrefix(name, "Benchmark")
		var ns float64
		found := false
		for i := 2; i+1 < len(f); i += 2 {
			v, err := strconv.ParseFloat(f[i], 64)
			if err != nil {
				continue
			}
			switch f[i+1] {
			case "ns/op":
				ns, found = v, true
			case "allocs/op":
				allocs[name] = append(allocs[name], v)
			}
		}
		if !found {
			continue
		}
		m := byName[name]
		if m == nil {
			m = &Micro{Name: name, Procs: procs}
			byName[name] = m
			order = append(order, name)
		}
		m.NsPerOp = append(m.NsPerOp, ns)
	}
	out := make([]Micro, 0, len(order))
	for _, name := range order {
		m := byName[name]
		m.Runs = len(m.NsPerOp)
		m.MedianNsPerOp = median(m.NsPerOp)
		m.PerSecond = 1e9 / m.MedianNsPerOp
		m.AllocsPerOp = median(allocs[name])
		out = append(out, *m)
	}
	return out
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func human(n float64) string {
	switch {
	case n >= 1e6:
		return strconv.FormatFloat(n/1e6, 'f', 1, 64) + "M"
	case n >= 1e3:
		return strconv.FormatFloat(n/1e3, 'f', 0, 64) + "k"
	}
	return strconv.FormatFloat(n, 'f', 0, 64)
}
