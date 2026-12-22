// Package e2e tests a running deployment of several replicas from outside:
// scripts/test-scale.sh starts one with compose.yaml and runs these inside
// its network. Without KATANA_E2E they are skipped.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

const (
	lb       = "http://lb:8080"
	verifier = "http://verifier:8090" // beside a tool: hears of revocations over NATS
	replicas = 3
	audience = "calendar"
)

var client = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{MaxIdleConnsPerHost: 256},
}

func setup(t *testing.T) {
	if os.Getenv("KATANA_E2E") == "" {
		t.Skip("KATANA_E2E is not set: run scripts/test-scale.sh")
	}
}

// each is the base URL of every replica that is up, around the balancer.
func each() []string {
	ips, _ := net.DefaultResolver.LookupHost(context.Background(), "server")
	slices.Sort(ips)
	for i, ip := range ips {
		ips[i] = "http://" + ip + ":8080"
	}
	return ips
}

func call(method, url, body string, headers ...string) (int, map[string]any, error) {
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	var out map[string]any
	json.Unmarshal(raw, &out)
	return res.StatusCode, out, err
}

// grant signs someone in, straight in the database since no email goes out,
// and makes a grant for an agent of theirs.
func grant(t *testing.T) (secret string) {
	t.Helper()
	ctx := context.Background()
	db, err := pgx.Connect(ctx, os.Getenv("KATANA_E2E_DB"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	email := uuid.NewString() + "@example.com"
	var session string
	if _, err = db.Exec(ctx, "INSERT INTO users (username, email) VALUES ('e2e', $1)", email); err == nil {
		err = db.QueryRow(ctx, "INSERT INTO sessions (email, expires_at) VALUES ($1, now() + interval '1 hour') RETURNING token::text", email).Scan(&session)
	}
	if err != nil {
		t.Fatal(err)
	}
	code, g, err := call("POST", lb+"/v1/grants", `{"agent_id":"scheduler-7","scopes":["events:write"],"audiences":["calendar"],"days":1}`, "Cookie", "session="+session)
	if code != 201 {
		t.Fatalf("grant: %d %v %v", code, g, err)
	}
	return g["secret"].(string)
}

func issue(base, secret string) (string, error) {
	code, tok, err := call("POST", base+"/v1/token", url.Values{
		"grant_type":         {agenttoken.GrantTypeTokenExchange},
		"subject_token":      {secret},
		"subject_token_type": {agenttoken.TokenTypeGrant},
		"actor_token":        {"scheduler-7"},
		"actor_token_type":   {agenttoken.TokenTypeAgentID},
		"audience":           {audience},
		"scope":              {"events:write"},
	}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	if code != 200 {
		return "", fmt.Errorf("issue: %d %v %w", code, tok, err)
	}
	return tok["access_token"].(string), nil
}

func verify(base, token string) (int, error) {
	code, _, err := call("POST", base+"/v1/verify", "", "Authorization", "Bearer "+token, "Katana-Audience", audience,
		"Katana-Action", "events.create", "Katana-Resource", `{"calendar":"none"}`)
	return code, err
}

func revoke(token string) error {
	code, body, err := call("POST", lb+"/v1/revoke", url.Values{"token": {token}}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	if code != 200 {
		return fmt.Errorf("revoke: %d %v %w", code, body, err)
	}
	return nil
}

// refusedAt polls base until it refuses token, and says how long that took.
func refusedAt(base, token string, within time.Duration) (time.Duration, error) {
	start := time.Now()
	for {
		code, err := verify(base, token)
		if code == http.StatusUnauthorized {
			return time.Since(start), nil
		}
		if time.Since(start) > within {
			return 0, fmt.Errorf("%s still answers %d (%v) %s after the revocation", base, code, err, within)
		}
		time.Sleep(500 * time.Microsecond)
	}
}

func percentile(d []time.Duration, p float64) time.Duration {
	slices.Sort(d)
	return d[min(len(d)-1, int(float64(len(d))*p))].Round(10 * time.Microsecond)
}

func TestReplicasAgree(t *testing.T) {
	setup(t)
	all := each()
	if len(all) != replicas {
		t.Fatalf("replicas: %v, want %d", all, replicas)
	}
	secret := grant(t)

	for _, signer := range all {
		tok, err := issue(signer, secret)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if code, err := verify(s, tok); code != 200 {
				t.Fatalf("%s answers %d (%v) to a token of %s", s, code, err, signer)
			}
		}
	}
	t.Logf("a token signed by any of %d replicas is good on all of them", len(all))

	// From the answer to a revocation until everyone refuses the token.
	var slowest, outside []time.Duration
	for range 50 {
		tok, err := issue(lb, secret)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range append(all, verifier) {
			if code, err := verify(s, tok); code != 200 && code != 403 { // 403: a good token, but the tool's policy says no
				t.Fatalf("%s answers %d (%v) to a good token", s, code, err)
			}
		}
		if err := revoke(tok); err != nil {
			t.Fatal(err)
		}
		took := make([]time.Duration, len(all)+1)
		var wg sync.WaitGroup
		for i, s := range append(all, verifier) {
			wg.Go(func() {
				d, err := refusedAt(s, tok, time.Second)
				if err != nil {
					t.Error(err)
				}
				took[i] = d
			})
		}
		wg.Wait()
		slowest = append(slowest, slices.Max(took[:len(all)]))
		outside = append(outside, took[len(all)])
	}
	t.Logf("50 revocations, from the answer until the last replica refuses: p50 %s, max %s", percentile(slowest, .5), percentile(slowest, 1))
	t.Logf("until the verifier beside the tool refuses: p50 %s, max %s", percentile(outside, .5), percentile(outside, 1))

	ip := fmt.Sprintf("10.%d.%d.%d", rand.IntN(256), rand.IntN(256), 1+rand.IntN(254))
	ok := 0
	for i := range 90 {
		if code, _, _ := call("GET", all[i%len(all)]+"/v1/normalizers", "", "X-Forwarded-For", ip); code == 200 {
			ok++
		}
	}
	if ok != 60 {
		t.Fatalf("%d of 90 requests from one address got through, want the limit of 60", ok)
	}
	t.Logf("90 requests from one address, spread over the replicas: 60 got through, the limit")
}

// TestNobodyNotices sends steady traffic through the balancer while
// scripts/test-scale.sh kills a replica, brings it back, and does the same to
// Redis. Every single request has to work.
func TestNobodyNotices(t *testing.T) {
	setup(t)
	const (
		length  = 30 * time.Second
		perSec  = 1000
		workers = 64
	)
	secret := grant(t)
	tok, err := issue(lb, secret)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), length)
	defer cancel()

	var failed atomic.Int64
	fail := func(what string, code int, err error) {
		if failed.Add(1) <= 10 {
			t.Errorf("%s: %d %v", what, code, err)
		}
	}
	var wg sync.WaitGroup

	// Checks, at a fixed rate whatever the server does.
	ticks := make(chan time.Time, perSec*int(length/time.Second))
	wg.Go(func() {
		defer close(ticks)
		start := time.Now()
		for i := 0; ctx.Err() == nil; i++ {
			at := start.Add(time.Duration(i) * time.Second / perSec)
			time.Sleep(time.Until(at))
			ticks <- at
		}
	})
	took := make([][]time.Duration, workers)
	for w := range workers {
		wg.Go(func() {
			for at := range ticks {
				if code, err := verify(lb, tok); code != 200 {
					fail("verify", code, err)
				}
				took[w] = append(took[w], time.Since(at))
			}
		})
	}

	// Agents come for tokens, use them, and give them back.
	var tokens int
	var lags []time.Duration
	wg.Go(func() {
		for ctx.Err() == nil {
			tokens++
			tok, err := issue(lb, secret)
			if err != nil {
				fail("issue", 0, err)
				continue
			}
			if code, err := verify(lb, tok); code != 200 {
				fail("verify a new token", code, err)
			}
			if err := revoke(tok); err != nil {
				fail("revoke", 0, err)
				continue
			}
			start := time.Now()
			for _, s := range each() {
				for {
					code, err := verify(s, tok)
					if code == 401 || err != nil { // err: the one that was killed
						break
					}
					if time.Since(start) > 5*time.Second {
						fail("still good 5 s after its revocation, on "+s, code, err)
						break
					}
					time.Sleep(time.Millisecond)
				}
			}
			lags = append(lags, time.Since(start))
			time.Sleep(200 * time.Millisecond)
		}
	})

	// The run only counts if a replica was really gone for a while.
	fewest := replicas
	wg.Go(func() {
		for ctx.Err() == nil {
			fewest = min(fewest, len(each()))
			time.Sleep(100 * time.Millisecond)
		}
	})
	t.Log("load started")
	wg.Wait()

	all := slices.Concat(took...)
	t.Logf("%d checks at %d/s, %d tokens issued, used and revoked: %d requests failed", len(all), perSec, tokens, failed.Load())
	t.Logf("checks through the balancer: p50 %s, p99 %s, max %s", percentile(all, .5), percentile(all, .99), percentile(all, 1))
	t.Logf("revocations, until every replica refuses: p50 %s, max %s (while Redis is gone, replicas read the database every second)", percentile(lags, .5), percentile(lags, 1))
	if fewest >= replicas {
		t.Errorf("all %d replicas were there all the time: nothing was tested", replicas)
	}
	if n := len(each()); n != replicas {
		t.Errorf("%d replicas at the end, want %d", n, replicas)
	}
}
