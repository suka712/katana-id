// Command policy compares Katana's policy engine with OPA on the same rules
// (rules.policy, given to OPA through policy.ToRego) and the same inputs, and
// records the run in bench/results. It is a module of its own so OPA's
// dependencies stay out of the server's.
//
//	go run . -duration 10s -note "..."
//
// First it checks that every engine decides every input the same way; a
// comparison of engines that disagree would mean nothing. Then, for each
// engine: latency per decision on one goroutine (timed one by one, with an
// HDR histogram), and decisions a second with every core deciding.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/version"

	"gitlab.com/nauri/katana-id/server/benchfmt"
	"gitlab.com/nauri/katana-id/server/policy"
)

func main() {
	duration := flag.Duration("duration", 10*time.Second, "time per engine for each phase")
	n := flag.Int("inputs", 10000, "distinct inputs, used in turn")
	label := flag.String("label", "dev-only", `"dev-only", or "headline" on the reference machines`)
	note := flag.String("note", "", "free text stored with the result")
	out := flag.String("out", "", "results directory (default <repo>/bench/results)")
	flag.Parse()
	ctx := context.Background()

	p, err := policy.Compile(rulesFile)
	if err != nil {
		log.Fatal(err)
	}
	f, _ := policy.Parse(rulesFile)
	o, err := newOPA(ctx, p)
	if err != nil {
		log.Fatal(err)
	}
	ins := inputs(*n, 1)
	parsed := make([]ast.Value, len(ins))
	allowed := 0
	for i, in := range ins {
		if parsed[i], err = ast.InterfaceToValue(in); err != nil {
			log.Fatal(err)
		}
		k := p.Allowed(in)
		a, err1 := o.allowed(ctx, in)
		b, err2 := o.allowedParsed(ctx, parsed[i])
		if err1 != nil || err2 != nil || a != k || b != k {
			log.Fatalf("input %d: katana %v, OPA %v %v (%v %v): the engines disagree", i, k, a, b, err1, err2)
		}
		if k {
			allowed++
		}
	}
	fmt.Printf("%d rules, %d inputs, %.0f%% allowed; every engine agrees on every input\n", len(f.Rules), len(ins), 100*float64(allowed)/float64(len(ins)))

	opaName := "OPA " + version.Version
	engines := []struct {
		name   string
		decide func(i int) bool
	}{
		{"Katana", func(i int) bool { return p.Allowed(ins[i]) }},
		{opaName + ", input converted ahead", func(i int) bool { ok, _ := o.allowedParsed(ctx, parsed[i]); return ok }},
		{opaName + ", Go map input", func(i int) bool { ok, _ := o.allowed(ctx, ins[i]); return ok }},
	}
	stats := &benchfmt.PolicyStats{Rules: len(f.Rules), Inputs: len(ins), Allowed: float64(allowed) / float64(len(ins)), Duration: duration.String(), Note: *note}
	for _, e := range engines {
		h := latency(e.decide, len(ins), *duration)
		rate := throughput(e.decide, len(ins), *duration)
		enc, _ := h.Encode(hdrhistogram.V2CompressedEncodingCookieBase)
		es := benchfmt.EngineStats{Name: e.name, LatencyNS: benchfmt.Summarize(h), PerSecond: rate, Histogram: string(enc)}
		stats.Engines = append(stats.Engines, es)
		l := es.LatencyNS
		fmt.Printf("%-40s ns: p50 %d  p99 %d  p99.9 %d  max %d   %.0f decisions/s on %d cores\n", e.name, l.P50, l.P99, l.P999, l.Max, rate, runtime.GOMAXPROCS(0))
	}
	k, best := stats.Engines[0].LatencyNS, stats.Engines[1].LatencyNS
	fmt.Printf("Katana is %.0fx faster than OPA at p50 and %.0fx at p99 (OPA's input converted ahead)\n", float64(best.P50)/float64(k.P50), float64(best.P99)/float64(k.P99))

	res, err := benchfmt.New("policy", *label)
	if err != nil {
		log.Fatal(err)
	}
	res.Policy = stats
	path, err := res.Save(*out)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("wrote", path)
}

// latency times each decision on one goroutine, after a warm-up.
func latency(decide func(int) bool, n int, d time.Duration) *hdrhistogram.Histogram {
	h := hdrhistogram.New(1, 10_000_000_000, 3) // 1 ns to 10 s
	for i, end := 0, time.Now().Add(d/10); time.Now().Before(end); i++ {
		decide(i % n)
	}
	runtime.GC()
	end := time.Now().Add(d)
	for i := 0; ; i++ {
		start := time.Now()
		decide(i % n)
		now := time.Now()
		h.RecordValue(max(now.Sub(start).Nanoseconds(), 1))
		if i%1024 == 0 && now.After(end) {
			return h
		}
	}
}

// throughput counts decisions with one goroutine per core, all deciding.
func throughput(decide func(int) bool, n int, d time.Duration) float64 {
	runtime.GC()
	var stop atomic.Bool
	var total atomic.Int64
	var wg sync.WaitGroup
	start := time.Now()
	for g := range runtime.GOMAXPROCS(0) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			count := int64(0)
			for i := g * 997; !stop.Load(); i++ {
				for range 64 {
					decide(i % n)
					i++
				}
				count += 64
			}
			total.Add(count)
		}()
	}
	time.Sleep(d)
	stop.Store(true)
	wg.Wait()
	return float64(total.Load()) / time.Since(start).Seconds()
}
