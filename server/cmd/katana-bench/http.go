package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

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

type LatencySummary struct {
	P50  int64   `json:"p50"`
	P90  int64   `json:"p90"`
	P99  int64   `json:"p99"`
	P999 int64   `json:"p99_9"`
	Max  int64   `json:"max"`
	Mean float64 `json:"mean"`
}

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
	path, err := res.save(*out)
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
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := stats{hist: newHist(), lag: newHist(), svc: newHist(), statuses: map[string]int64{}}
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

	start := time.Now()
	interval := float64(time.Second) / float64(rate)
	for i := int64(0); i < total; {
		due := min(int64(float64(time.Since(start))/interval)+1, total)
		for ; i < due; i++ {
			jobs <- start.Add(time.Duration(float64(i) * interval))
		}
		time.Sleep(50 * time.Microsecond)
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

func summarize(h *hdrhistogram.Histogram) LatencySummary {
	return LatencySummary{
		P50: h.ValueAtQuantile(50), P90: h.ValueAtQuantile(90), P99: h.ValueAtQuantile(99),
		P999: h.ValueAtQuantile(99.9), Max: h.Max(), Mean: h.Mean(),
	}
}
