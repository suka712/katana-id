package main

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"gitlab.com/nauri/katana-id/server/internal/config"
	"gitlab.com/nauri/katana-id/server/revbus"
)

// newReplicas runs n servers with the same Postgres, Redis and secret. They
// need a disposable Redis in TEST_REDIS_URL; CI sets it.
func newReplicas(t *testing.T, redisURL string, n int) []*server {
	if redisURL == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	// A client address of its own, so that tests don't share its limits.
	ip := fmt.Sprintf("10.%d.%d.%d", rand.IntN(256), rand.IntN(256), 1+rand.IntN(254))
	out := make([]*server, n)
	for i := range out {
		out[i] = newServerWith(t, &config.Env{RedisURL: redisURL, SigningSecret: "a secret for tests, 32 bytes long", TrustedProxies: 1})
		out[i].ip = ip
	}
	return out
}

func (s *server) revokeToken(tok string) {
	s.t.Helper()
	if code, _ := s.do("POST", "/v1/revoke", url.Values{"token": {tok}}.Encode(), "Content-Type", "application/x-www-form-urlencoded"); code != 200 {
		s.t.Fatalf("revoke: %d", code)
	}
}

func (s *server) check(tok string) int {
	code, _ := s.verifyCode(tok)
	return code
}

// refusedBy waits until s refuses token, and returns how long it took.
func (s *server) refusedBy(token string, within time.Duration) time.Duration {
	s.t.Helper()
	start := time.Now()
	for s.check(token) != 401 {
		if time.Since(start) > within {
			s.t.Fatalf("still accepted %s after it was revoked", within)
		}
		time.Sleep(time.Millisecond)
	}
	return time.Since(start)
}

func TestReplicasActAsOne(t *testing.T) {
	all := newReplicas(t, os.Getenv("TEST_REDIS_URL"), 3)
	a, b, c := all[0], all[1], all[2]
	cookie := a.signIn()
	id, secret := a.grant(cookie, "scheduler-7")

	// Whoever signs a token, everyone accepts it.
	var toks []string
	for i, signer := range all {
		tok := signer.token(secret, "scheduler-7")
		for j, s := range all {
			if code := s.check(tok); code != 200 {
				t.Fatalf("replica %d answers %d to a token of replica %d", j, code, i)
			}
		}
		toks = append(toks, tok)
	}

	// Whoever hears of a revocation, everyone refuses the token.
	b.revokeToken(toks[0])
	for i, s := range all {
		t.Logf("replica %d refuses a token revoked on replica 1 after %s", i, s.refusedBy(toks[0], time.Second))
		if s.check(toks[1]) != 200 {
			t.Fatal("another token went with it")
		}
	}
	if code, _ := c.do("DELETE", "/v1/grants/"+id, "", "Cookie", cookie); code != 204 {
		t.Fatalf("revoke grant: %d", code)
	}
	for _, s := range all {
		s.refusedBy(toks[1], time.Second)
		s.refusedBy(toks[2], time.Second)
	}

	// One that starts now knows both: the keys, and what was revoked.
	_, secret = a.grant(cookie, "scheduler-7")
	live := a.token(secret, "scheduler-7")
	d := newReplicas(t, os.Getenv("TEST_REDIS_URL"), 1)[0]
	if d.check(live) != 200 || d.check(toks[0]) != 401 || d.check(toks[1]) != 401 {
		t.Fatal("a replica that starts later disagrees with the others")
	}
}

func TestReplicasShareLimits(t *testing.T) {
	all := newReplicas(t, os.Getenv("TEST_REDIS_URL"), 3)
	ok := 0
	for i := range 90 {
		if code, _ := all[i%3].do("GET", "/v1/normalizers", ""); code == 200 {
			ok++
		}
	}
	if ok != 60 {
		t.Fatalf("%d of 90 requests got through three replicas, want the limit of 60", ok)
	}
}

// Without Redis, replicas read revocations from the database and count
// limits alone. Nobody gets an error for it.
func TestRedisOutage(t *testing.T) {
	link := newLink(t, os.Getenv("TEST_REDIS_URL"))
	all := newReplicas(t, link.url, 2)
	a, b := all[0], all[1]
	_, secret := a.grant(a.signIn(), "scheduler-7")
	one, two, three := a.token(secret, "scheduler-7"), a.token(secret, "scheduler-7"), a.token(secret, "scheduler-7")

	link.cut()
	if b.check(one) != 200 {
		t.Fatal("no Redis, no checks")
	}
	a.revokeToken(one)
	t.Logf("without Redis, refused on the other replica after %s", b.refusedBy(one, 5*time.Second))
	if code, body := b.do("GET", "/v1/normalizers", ""); code != 200 {
		t.Fatalf("without Redis: %d %v", code, body)
	}
	if b.metric("katana_rate_limit_alone_total") == 0 || b.metric("katana_revocation_bus_down_seconds") == 0 {
		t.Fatal("the metrics don't show the outage")
	}

	// A Redis that comes back empty changes nothing.
	link.rdb.Del(context.Background(), revbus.RedisStream)
	link.mend()
	for i := 0; b.metric("katana_revocation_bus_down_seconds") != 0; i++ {
		if i == 50 {
			t.Fatal("Redis is back, but the replica doesn't follow it")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if b.check(one) != 401 || b.check(two) != 200 {
		t.Fatal("the end of the outage changed what is revoked")
	}
	a.revokeToken(two)
	t.Logf("with Redis back, after %s", b.refusedBy(two, time.Second))
	if a.check(three) != 200 || b.check(three) != 200 {
		t.Fatal("the last token went with the others")
	}
}

// link is a TCP connection to Redis that can be cut.
type link struct {
	url  string
	rdb  *redis.Client // around the link
	mu   sync.Mutex
	down bool
	open map[net.Conn]bool
}

func newLink(t *testing.T, redisURL string) *link {
	if redisURL == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	u, err := url.Parse(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	o, _ := redis.ParseURL(redisURL)
	l := &link{rdb: redis.NewClient(o), open: map[net.Conn]bool{}}
	t.Cleanup(func() { l.rdb.Close() })
	target := u.Host
	u.Host = ln.Addr().String()
	l.url = u.String()
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			l.mu.Lock()
			out, err := net.Dial("tcp", target)
			if l.down || err != nil {
				in.Close()
				if err == nil {
					out.Close()
				}
				l.mu.Unlock()
				continue
			}
			l.open[in], l.open[out] = true, true
			l.mu.Unlock()
			go func() { io.Copy(out, in); out.Close() }()
			go func() { io.Copy(in, out); in.Close() }()
		}
	}()
	return l
}

func (l *link) cut() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = true
	for c := range l.open {
		c.Close()
	}
	clear(l.open)
}

func (l *link) mend() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = false
}
