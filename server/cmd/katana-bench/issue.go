package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/db"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
)

// issueCmd loads the token exchange (POST /v1/token) of a running API
// server at a fixed rate. Each request trades a grant for a 5-minute
// token: the server looks the grant up in Postgres, then signs.
//
// It makes its own users and grants in the server's database first (-db),
// one grant per user. With -forwarded (the default), each grant's requests
// carry their own X-Forwarded-For address, as agents on separate hosts
// would; run the server with TRUSTED_PROXIES=1 so its per-address limit
// (600 a minute on /v1/token) sees them apart. Keep rate/grants under 10.
func issueCmd(args []string) error {
	fs := flag.NewFlagSet("issue", flag.ExitOnError)
	dbURL := fs.String("db", "", "the server's Postgres URL, to make grants in")
	target := fs.String("url", "http://127.0.0.1:8080/v1/token", "token endpoint")
	grants := fs.Int("grants", 5000, "grants (and users) to make and use, round-robin")
	forwarded := fs.Bool("forwarded", true, "send each grant from its own X-Forwarded-For address")
	rate := fs.Int("rate", 5000, "requests per second")
	duration := fs.Duration("duration", time.Minute, "measured time")
	warmup := fs.Duration("warmup", 10*time.Second, "time at full rate before measuring")
	workers := fs.Int("workers", 512, "requests in flight at most")
	label := fs.String("label", "dev-only", `"dev-only", or "headline" on the reference machines`)
	note := fs.String("note", "", "free text stored with the result, e.g. what else ran on the machine")
	out := fs.String("out", "", "results directory (default <repo>/bench/results)")
	fs.Parse(args)
	if *dbURL == "" || *rate <= 0 || *grants <= 0 || *workers <= 0 {
		return errors.New("-db is required; rate, grants and workers must be positive")
	}
	if *forwarded && float64(*rate)/float64(*grants)*60 > 600 {
		return fmt.Errorf("%d req/s over %d grants is %.0f a minute per address, over the server's 600: use more grants", *rate, *grants, float64(*rate)/float64(*grants)*60)
	}

	bodies, err := makeGrants(*dbURL, *grants)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns: *workers, MaxIdleConnsPerHost: *workers,
			IdleConnTimeout: time.Minute, DisableCompression: true,
		},
	}
	var next atomic.Uint64
	g := &generator{send: func() string {
		i := next.Add(1) % uint64(len(bodies))
		req, _ := http.NewRequest(http.MethodPost, *target, strings.NewReader(bodies[i]))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if *forwarded {
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255))
		}
		return do(client, req)
	}}

	if *warmup > 0 {
		fmt.Printf("warming up for %s at %d req/s\n", *warmup, *rate)
		g.run(*rate, *warmup, *workers)
	}
	fmt.Printf("measuring for %s at %d req/s\n", *duration, *rate)
	s := g.run(*rate, *duration, *workers)

	res, err := newResult("http-issue", *label)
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
		URL: *target, TargetRate: *rate, Duration: duration.String(), Warmup: warmup.String(),
		Tokens: *grants, Workers: *workers,
		Sent: s.sent, OK: s.ok, Failed: s.sent - s.ok,
		Achieved:  float64(s.ok) / s.elapsed.Seconds(),
		LatencyUS: summarize(s.hist), SendLagUS: summarize(s.lag), ServiceUS: summarize(s.svc),
		Statuses: statuses, Histogram: string(enc), Note: *note,
	}
	path, err := res.Save(*out)
	if err != nil {
		return err
	}
	l := res.HTTP.LatencyUS
	fmt.Printf("sent %d, ok %d, failed %d, %.0f tokens/s; statuses %v\n", s.sent, s.ok, s.sent-s.ok, res.HTTP.Achieved, statuses)
	fmt.Printf("latency µs: p50 %d  p90 %d  p99 %d  p99.9 %d  max %d\n", l.P50, l.P90, l.P99, l.P999, l.Max)
	fmt.Println("wrote", path)
	return nil
}

// makeGrants makes n users with one grant each, and returns the exchange
// request body for each grant.
func makeGrants(dbURL string, n int) ([]string, error) {
	ctx := context.Background()
	if err := db.RunMigrations(dbURL); err != nil {
		return nil, err
	}
	q, pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	bodies := make([]string, n)
	for i := range n {
		user, err := q.CreateUser(ctx, gendb.CreateUserParams{Username: "bench", Email: fmt.Sprintf("bench-%s-%d@bench.katana.local", run, i)})
		if err != nil {
			return nil, err
		}
		secret := agenttoken.NewGrantSecret()
		sum := agenttoken.HashGrantSecret(secret)
		agent := "bench-agent-" + strconv.Itoa(i%100)
		if _, err := q.CreateGrant(ctx, gendb.CreateGrantParams{
			UserID: user.ID, AgentID: agent, Scopes: []string{"bench:call"}, Audiences: []string{"bench"},
			Prefix: secret[:12], SecretHash: sum[:],
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(24 * time.Hour), Valid: true},
		}); err != nil {
			return nil, err
		}
		bodies[i] = url.Values{
			"grant_type":         {agenttoken.GrantTypeTokenExchange},
			"subject_token":      {secret},
			"subject_token_type": {agenttoken.TokenTypeGrant},
			"actor_token":        {agent},
			"actor_token_type":   {agenttoken.TokenTypeAgentID},
			"audience":           {"bench"},
			"scope":              {"bench:call"},
		}.Encode()
	}
	fmt.Printf("made %d grants\n", n)
	return bodies, nil
}
