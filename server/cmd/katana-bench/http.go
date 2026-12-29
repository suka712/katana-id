package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// httpCmd sends requests at a fixed rate whatever the server does (open loop)
// and records every latency in an HDR histogram.
func httpCmd(args []string) error {
	fs := flag.NewFlagSet("http", flag.ExitOnError)
	keysDir := fs.String("keys", "bench-keys", "directory made by 'katana-bench keys'")
	url := fs.String("url", "http://127.0.0.1:8090/v1/verify", "verify endpoint")
	issuer := fs.String("issuer", "https://bench.katana.local", "iss to put in the tokens; the verifier must trust it")
	audience := fs.String("audience", "bench", "audience to put in the tokens and ask for")
	rate := fs.Int("rate", 10000, "requests per second")
	duration := fs.Duration("duration", time.Minute, "measured time")
	warmup := fs.Duration("warmup", 10*time.Second, "time at full rate before measuring")
	tokens := fs.Int("tokens", 10000, "distinct tokens to send, round-robin")
	workers := fs.Int("workers", 1024, "requests in flight at most")
	label := fs.String("label", "dev-only", `"dev-only", or "headline" on the reference machines`)
	note := fs.String("note", "", "free text stored with the result, e.g. what else ran on the machine")
	out := fs.String("out", "", "results directory (default <repo>/bench/results)")
	fs.Parse(args)
	if *rate <= 0 || *tokens <= 0 || *workers <= 0 {
		return errors.New("rate, tokens and workers must be positive")
	}

	key, err := loadKey(*keysDir)
	if err != nil {
		return err
	}
	ring, err := agenttoken.NewKeyringWith(key, time.Hour)
	if err != nil {
		return err
	}
	// Tokens must outlive the run, so these live longer than real ones.
	iss := &agenttoken.Issuer{Name: *issuer, Keys: ring, TTL: *warmup + *duration + 10*time.Minute}
	auth := make([]string, *tokens)
	for i := range auth {
		tok, _, err := iss.Issue(agenttoken.Request{
			UserID: "bench-user-" + strconv.Itoa(i), AgentID: "bench-agent-" + strconv.Itoa(i%100),
			Audience: *audience, Scopes: []string{"bench:call"}, TaskID: "bench-" + strconv.Itoa(i),
		})
		if err != nil {
			return err
		}
		auth[i] = "Bearer " + tok
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        *workers,
			MaxIdleConnsPerHost: *workers,
			IdleConnTimeout:     time.Minute,
			DisableCompression:  true,
		},
	}
	g := &generator{client: client, url: *url, audience: *audience, auth: auth}

	if *warmup > 0 {
		fmt.Printf("warming up for %s at %d req/s\n", *warmup, *rate)
		g.run(*rate, *warmup, *workers)
	}
	fmt.Printf("measuring for %s at %d req/s\n", *duration, *rate)
	s := g.run(*rate, *duration, *workers)

	res, err := newResult("http-verify", *label)
	if err != nil {
		return err
	}
	enc, err := s.hist.Encode(hdrhistogram.V2CompressedEncodingCookieBase)
	if err != nil {
		return err
	}
	statuses := map[string]int64{}
	for code, n := range s.statuses {
		statuses[code] = n
	}
	res.HTTP = &HTTPStats{
		URL: *url, TargetRate: *rate, Duration: duration.String(), Warmup: warmup.String(),
		Tokens: *tokens, Workers: *workers,
		Sent: s.sent, OK: s.ok, Failed: s.sent - s.ok,
		Achieved:  float64(s.ok) / s.elapsed.Seconds(),
		LatencyUS: summarize(s.hist),
		SendLagUS: summarize(s.lag),
		ServiceUS: summarize(s.svc),
		Statuses:  statuses,
		Histogram: string(enc),
		Note:      *note,
	}
	path, err := res.Save(*out)
	if err != nil {
		return err
	}
	l := res.HTTP.LatencyUS
	fmt.Printf("sent %d, ok %d, failed %d, %.0f req/s\n", s.sent, s.ok, s.sent-s.ok, res.HTTP.Achieved)
	for _, row := range []struct {
		name string
		l    LatencySummary
	}{{"latency", l}, {"  send lag", res.HTTP.SendLagUS}, {"  service", res.HTTP.ServiceUS}} {
		fmt.Printf("%-11s µs: p50 %d  p90 %d  p99 %d  p99.9 %d  max %d\n", row.name, row.l.P50, row.l.P90, row.l.P99, row.l.P999, row.l.Max)
	}
	fmt.Println("wrote", path)
	return nil
}

type generator struct {
	client   *http.Client
	url      string
	audience string
	auth     []string
	next     atomic.Uint64
}

type stats struct {
	hist     *hdrhistogram.Histogram
	lag, svc *hdrhistogram.Histogram
	sent, ok int64
	statuses map[string]int64
	elapsed  time.Duration
}

func newHist() *hdrhistogram.Histogram { return hdrhistogram.New(1, 60_000_000, 3) } // 1 µs to 60 s

// run sends rate requests per second for d. A dispatcher works out how many
// requests are due by now and hands each its due time; workers send them. If
// every worker is busy the dispatcher waits, and the wait counts as latency.
func (g *generator) run(rate int, d time.Duration, workers int) stats {
	total := int64(float64(rate) * d.Seconds())
	jobs := make(chan time.Time, workers*4)
	results := make(chan stats, workers)
	var wg, ready sync.WaitGroup
	ready.Add(workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := stats{hist: newHist(), lag: newHist(), svc: newHist(), statuses: map[string]int64{}}
			ready.Done()
			for due := range jobs {
				picked := time.Now()
				code := g.send()
				done := time.Now()
				s.hist.RecordValue(max(done.Sub(due).Microseconds(), 1))
				s.lag.RecordValue(max(picked.Sub(due).Microseconds(), 1))
				s.svc.RecordValue(max(done.Sub(picked).Microseconds(), 1))
				s.sent++
				if code == "200" {
					s.ok++
				}
				s.statuses[code]++
			}
			results <- s
		}()
	}

	// The workers' histograms take half a gigabyte. Making them, and clearing
	// away the warm-up's, must not hold up the first requests.
	ready.Wait()
	runtime.GC()
	sleep, done := steadyPace()
	defer done()

	start := time.Now()
	interval := float64(time.Second) / float64(rate)
	for i := int64(0); i < total; {
		due := min(int64(float64(time.Since(start))/interval)+1, total)
		for ; i < due; i++ {
			jobs <- start.Add(time.Duration(float64(i) * interval))
		}
		sleep(50 * time.Microsecond)
	}
	close(jobs)
	wg.Wait()
	elapsed := time.Since(start)
	close(results)

	all := stats{hist: newHist(), lag: newHist(), svc: newHist(), statuses: map[string]int64{}, elapsed: elapsed}
	for s := range results {
		all.hist.Merge(s.hist)
		all.lag.Merge(s.lag)
		all.svc.Merge(s.svc)
		all.sent += s.sent
		all.ok += s.ok
		for k, v := range s.statuses {
			all.statuses[k] += v
		}
	}
	return all
}

func (g *generator) send() string {
	req, _ := http.NewRequest(http.MethodPost, g.url, nil)
	req.Header.Set("Authorization", g.auth[g.next.Add(1)%uint64(len(g.auth))])
	req.Header.Set("Katana-Audience", g.audience)
	res, err := g.client.Do(req)
	if err != nil {
		return "error"
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return strconv.Itoa(res.StatusCode)
}
