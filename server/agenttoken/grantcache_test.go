package agenttoken

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingGrants is a store that counts lookups, can revoke, and can hold a
// lookup until told to go on.
type countingGrants struct {
	MemoryGrants
	calls   atomic.Int32
	mu      sync.Mutex
	revoked map[string]bool
	hold    chan struct{} // when set, a lookup waits for it after reading
	read    chan struct{} // and says so here first
}

func (g *countingGrants) LookupGrant(ctx context.Context, secret string) (Grant, error) {
	g.calls.Add(1)
	gr, err := g.MemoryGrants.LookupGrant(ctx, secret)
	g.mu.Lock()
	if err == nil && g.revoked[gr.ID] {
		gr, err = Grant{}, ErrUnknownGrant
	}
	hold, read := g.hold, g.read
	g.mu.Unlock()
	if hold != nil {
		read <- struct{}{}
		<-hold
	}
	return gr, err
}

func (g *countingGrants) revoke(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.revoked == nil {
		g.revoked = map[string]bool{}
	}
	g.revoked[id] = true
}

type grantClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *grantClock) now() time.Time               { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *grantClock) set(t time.Time)              { c.mu.Lock(); defer c.mu.Unlock(); c.t = t }
func (c *grantClock) at(d time.Duration) time.Time { return time.Unix(1_900_000_000, 0).Add(d) }

func testGrant(id string, expires time.Time) Grant {
	return Grant{ID: id, UserID: "u-" + id, AgentID: "scheduler-7", Scopes: []string{"events:read", "events:write"}, Audiences: []string{"calendar"}, ExpiresAt: expires}
}

func TestGrantCacheKeeps(t *testing.T) {
	clk := &grantClock{}
	clk.set(clk.at(0))
	store := &countingGrants{}
	store.Add("ktg_a", testGrant("a", clk.at(time.Hour)))
	store.Add("ktg_short", testGrant("short", clk.at(10*time.Second)))
	c := NewGrantCache(store, 30*time.Second, 100)
	c.now = clk.now
	ctx := context.Background()

	for range 3 {
		if g, err := c.LookupGrant(ctx, "ktg_a"); err != nil || g.ID != "a" {
			t.Fatal(g, err)
		}
	}
	if n := store.calls.Load(); n != 1 {
		t.Errorf("3 lookups, %d from the store", n)
	}
	for range 2 {
		if _, err := c.LookupGrant(ctx, "ktg_nope"); !errors.Is(err, ErrUnknownGrant) {
			t.Fatal(err)
		}
	}
	if n := store.calls.Load(); n != 3 {
		t.Errorf("an unknown secret was kept: %d store calls", n)
	}

	// A copy lasts maxAge, and never past the grant's own expiry.
	c.LookupGrant(ctx, "ktg_short")
	clk.set(clk.at(29 * time.Second))
	before := store.calls.Load()
	c.LookupGrant(ctx, "ktg_a")
	if store.calls.Load() != before {
		t.Error("a 29 s old copy wasn't used")
	}
	c.LookupGrant(ctx, "ktg_short")
	if store.calls.Load() != before+1 {
		t.Error("a copy was used past its grant's expiry")
	}
	clk.set(clk.at(30 * time.Second))
	c.LookupGrant(ctx, "ktg_a")
	if store.calls.Load() != before+2 {
		t.Error("a 30 s old copy was used")
	}
	if hits, misses := c.Stats(); hits != 3 || misses != 6 {
		t.Errorf("stats %d hits %d misses", hits, misses)
	}
}

// TestGrantCacheRevocation is the case the cutoff is for: a node that
// didn't hear of a revocation issues a token from its copy afterwards. With
// the revocation's own time as the cutoff, that token would be accepted;
// with Cutoff, every verifier refuses it.
func TestGrantCacheRevocation(t *testing.T) {
	clk := &grantClock{}
	clk.set(clk.at(0))
	keys, err := NewKeyring(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	iss := &Issuer{Name: "https://katana.test", Keys: keys, Now: clk.now}
	store := &countingGrants{}
	store.Add("ktg_a", testGrant("a", clk.at(time.Hour)))
	c := NewGrantCache(store, 30*time.Second, 100)
	c.now = clk.now
	ctx := context.Background()

	if _, err := c.LookupGrant(ctx, "ktg_a"); err != nil {
		t.Fatal(err)
	}
	revokedAt := clk.at(2 * time.Second)
	store.revoke("a") // on another node; this one never hears of it

	clk.set(clk.at(20 * time.Second))
	g, err := c.LookupGrant(ctx, "ktg_a")
	if err != nil {
		t.Fatalf("the copy should still be used: %v", err)
	}
	token, _, err := iss.Issue(Request{UserID: g.UserID, AgentID: g.AgentID, Audience: "calendar", Scopes: g.Scopes, TaskID: "t", GrantID: g.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		cutoff time.Time
		want   string
	}{
		{"cut off at the revocation", revokedAt, ""},
		{"cut off with Cutoff", c.Cutoff(revokedAt), "revoked"},
	} {
		v := NewVerifier(Config{Issuer: iss.Name, Keys: keys, Now: clk.now})
		if err := v.Apply(Revocation{Kind: RevokeGrant, Grant: "a", At: tc.cutoff.Unix()}); err != nil {
			t.Fatal(err)
		}
		_, err := v.Verify(token, "calendar")
		var e *Error
		got := ""
		if errors.As(err, &e) {
			got = e.Code
		} else if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}

	// Once the copy is too old, the store says no.
	clk.set(clk.at(30 * time.Second))
	if _, err := c.LookupGrant(ctx, "ktg_a"); !errors.Is(err, ErrUnknownGrant) {
		t.Errorf("after the copy: %v", err)
	}
	if c.Size() != 0 {
		t.Errorf("%d kept", c.Size())
	}
}

// TestGrantCacheForget: Forget drops the copy, and also the one a lookup
// already under way would keep.
func TestGrantCacheForget(t *testing.T) {
	store := &countingGrants{}
	store.Add("ktg_a", testGrant("a", time.Now().Add(time.Hour)))
	c := NewGrantCache(store, time.Minute, 100)
	ctx := context.Background()

	c.LookupGrant(ctx, "ktg_a")
	c.Forget("a")
	c.LookupGrant(ctx, "ktg_a")
	if n := store.calls.Load(); n != 2 {
		t.Errorf("after Forget the copy was used: %d store calls", n)
	}

	c.Forget("a") // as if the lookup below had begun before the revocation
	store.mu.Lock()
	store.hold, store.read = make(chan struct{}), make(chan struct{})
	store.mu.Unlock()
	c2 := NewGrantCache(store, time.Minute, 100)
	done := make(chan error)
	go func() { _, err := c2.LookupGrant(ctx, "ktg_a"); done <- err }()
	<-store.read // it has read the grant, live
	c2.Forget("a")
	close(store.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if c2.Size() != 0 {
		t.Error("a lookup begun before Forget kept its copy")
	}
}

func TestGrantCacheBounded(t *testing.T) {
	store := &countingGrants{}
	c := NewGrantCache(store, time.Minute, 160)
	ctx := context.Background()
	for i := range 2000 {
		s := fmt.Sprintf("ktg_%d", i)
		store.Add(s, testGrant(fmt.Sprint(i), time.Now().Add(time.Hour)))
		if _, err := c.LookupGrant(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if n := c.Size(); n > 160 || n < 100 {
		t.Errorf("%d kept, limit 160", n)
	}
	for i := range c.shards {
		if a, b := len(c.shards[i].bySum), len(c.shards[i].ids); a != b {
			t.Errorf("shard %d: %d copies, %d ids", i, a, b)
		}
	}
}

// TestGrantCacheMemory measures a full cache of the size the API uses.
func TestGrantCacheMemory(t *testing.T) {
	const n = 20_000
	store := &countingGrants{}
	secrets := make([]string, n)
	for i := range secrets {
		secrets[i] = NewGrantSecret()
		store.Add(secrets[i], testGrant(fmt.Sprintf("%08d-1c2b-4d5e-8f90-123456789abc", i), time.Now().Add(time.Hour)))
	}
	ctx := context.Background()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	c := NewGrantCache(store, time.Minute, n)
	for _, s := range secrets {
		c.LookupGrant(ctx, s)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	used := after.HeapAlloc - before.HeapAlloc
	// Shards fill unevenly, so some evict a little before the total is reached.
	t.Logf("%d grants kept: %.1f MB beyond the store's own copies, %d B each", c.Size(), float64(used)/1e6, used/uint64(c.Size()))
	if used > 16<<20 {
		t.Errorf("%d MB for %d grants", used>>20, n)
	}
	runtime.KeepAlive(c)
}

func BenchmarkGrantCacheHit(b *testing.B) {
	store := &countingGrants{}
	store.Add("ktg_a", testGrant("a", time.Now().Add(time.Hour)))
	c := NewGrantCache(store, time.Minute, 100)
	ctx := context.Background()
	c.LookupGrant(ctx, "ktg_a")
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			c.LookupGrant(ctx, "ktg_a")
		}
	})
}
