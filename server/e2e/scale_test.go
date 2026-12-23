// Package e2e tests a running deployment of several replicas from outside:
// scripts/test-scale.sh starts one with compose.yaml and runs these inside
// its network. Without KATANA_E2E they are skipped.
package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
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
	"gitlab.com/nauri/katana-id/server/revbus"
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

// refusedBy asks the verifier at base about token.
func refusedBy(base, token string) func() bool {
	return func() bool {
		code, _ := verify(base, token)
		return code == http.StatusUnauthorized
	}
}

// far is a verifier outside Katana's network: all it has is the public URL.
type far struct {
	v *agenttoken.Verifier
	f *revbus.FeedFollower
}

func outside(t *testing.T) far {
	t.Helper()
	keys, err := agenttoken.NewRemoteKeys(t.Context(), lb+"/.well-known/jwks.json")
	if err != nil {
		t.Fatal(err)
	}
	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: "http://localhost:8080", Keys: keys, CacheSize: 1 << 10})
	f := revbus.FollowFeed(t.Context(), lb+"/v1/revocations", v, nil)
	select {
	case <-f.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("the feed never caught up")
	}
	return far{v, f}
}

func (o far) refused(token string) func() bool {
	return func() bool {
		_, err := o.v.Verify(token, audience)
		return errors.Is(err, agenttoken.ErrRevoked)
	}
}

// revokeEverywhere revokes token and says how long after sending the request
// each of checks first refused it.
func revokeEverywhere(token string, checks map[string]func() bool, within time.Duration) (map[string]time.Duration, error) {
	var mu sync.Mutex
	took := map[string]time.Duration{}
	var late error
	var wg sync.WaitGroup
	start := time.Now()
	for who, refused := range checks {
		wg.Go(func() {
			for !refused() {
				if time.Since(start) > within {
					mu.Lock()
					late = fmt.Errorf("%s still accepts a token %s after its revocation was sent", who, within)
					mu.Unlock()
					return
				}
				time.Sleep(200 * time.Microsecond)
			}
			mu.Lock()
			took[who] = time.Since(start)
			mu.Unlock()
		})
	}
	err := revoke(token)
	wg.Wait()
	return took, errors.Join(err, late)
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

	// From sending a revocation until everyone refuses the token.
	far := outside(t)
	where := map[string][]time.Duration{}
	const rounds = 200
	for range rounds {
		tok, err := issue(lb, secret)
		if err != nil {
			t.Fatal(err)
		}
		checks := map[string]func() bool{"the verifier beside the tool, over NATS": refusedBy(verifier, tok), "a verifier outside, over the feed": far.refused(tok)}
		for _, s := range all {
			checks[s] = refusedBy(s, tok)
		}
		for who, refused := range checks {
			if refused() {
				t.Fatalf("%s refuses a good token", who)
			}
		}
		took, err := revokeEverywhere(tok, checks, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		last := time.Duration(0)
		for who, d := range took {
			if strings.HasPrefix(who, "http://") {
				last = max(last, d)
				continue
			}
			where[who] = append(where[who], d)
		}
		where["the last of the replicas"] = append(where["the last of the replicas"], last)
	}
	t.Logf("%d revocations, from sending the request until these refuse the token:", rounds)
	for _, who := range slices.Sorted(maps.Keys(where)) {
		t.Logf("  %-40s p50 %s, p99 %s, max %s", who, percentile(where[who], .5), percentile(where[who], .99), percentile(where[who], 1))
	}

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
// Redis. Every single request has to work, and every revocation has to be in
// force everywhere within a second.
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

	o := outside(t)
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
			checks := map[string]func() bool{"a verifier outside": o.refused(tok)}
			for _, s := range each() {
				checks[s] = func() bool {
					code, err := verify(s, tok)
					return code == 401 || err != nil // err: the one that was killed
				}
			}
			took, err := revokeEverywhere(tok, checks, time.Second)
			if err != nil {
				fail("revoke", 0, err)
				continue
			}
			lags = append(lags, slices.Max(slices.Collect(maps.Values(took))))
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
	t.Logf("revocations, from sending one until every replica and a verifier on the feed refuse: p50 %s, max %s", percentile(lags, .5), percentile(lags, 1))
	if fewest >= replicas {
		t.Errorf("all %d replicas were there all the time: nothing was tested", replicas)
	}
	if n := len(each()); n != replicas {
		t.Errorf("%d replicas at the end, want %d", n, replicas)
	}
}
