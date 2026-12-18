package ratelimit

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"gitlab.com/nauri/katana-id/server/internal/natsembed"
)

func TestParseLimit(t *testing.T) {
	for in, want := range map[string]Limit{
		"10/s":     {10, 10},
		"600/m":    {10, 10},
		"10/s:25":  {10, 25},
		"30/h":     {30.0 / 3600, 1},
		"0.5/s:3":  {0.5, 3},
		"7200/h:1": {2, 1},
	} {
		got, err := ParseLimit(in)
		if err != nil || math.Abs(got.Rate-want.Rate) > 1e-12 || got.Burst != want.Burst {
			t.Errorf("%q: %+v %v, want %+v", in, got, err, want)
		}
		if again, _ := ParseLimit(got.String()); math.Abs(again.Rate-got.Rate) > 1e-9 || again.Burst != got.Burst {
			t.Errorf("%q written as %q reads back as %+v", in, got, again)
		}
	}
	for _, bad := range []string{"", "10", "10/d", "-1/s", "0/s", "x/s", "10/s:0", "10/s:x"} {
		if _, err := ParseLimit(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// clock is a fake time for the limiter.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newAt(t *testing.T, l Limits) (*Limiter, *clock) {
	t.Helper()
	lim, err := New(l)
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)}
	lim.now = c.now
	return lim, c
}

func allowN(lim *Limiter, user, agent string, n int) int {
	ok := 0
	for range n {
		if a, _ := lim.Allow(user, agent); a {
			ok++
		}
	}
	return ok
}

func TestAgentBucket(t *testing.T) {
	lim, c := newAt(t, Limits{Agent: Limit{Rate: 10, Burst: 5}})
	if n := allowN(lim, "u", "a", 20); n != 5 {
		t.Fatalf("burst: %d allowed, want 5", n)
	}
	ok, wait := lim.Allow("u", "a")
	if ok || wait != 100*time.Millisecond {
		t.Fatalf("empty: %v, wait %s", ok, wait)
	}
	c.advance(250 * time.Millisecond) // 2.5 tokens
	if n := allowN(lim, "u", "a", 10); n != 2 {
		t.Fatalf("after 250ms: %d allowed, want 2", n)
	}
	if n := allowN(lim, "u", "b", 10); n != 5 {
		t.Fatalf("another agent has its own bucket: %d", n)
	}
	c.advance(time.Hour)
	if n := allowN(lim, "u", "a", 10); n != 5 {
		t.Fatalf("a bucket never holds more than its burst: %d", n)
	}
}

func TestUserBucketSpansAgents(t *testing.T) {
	lim, c := newAt(t, Limits{Agent: Limit{Rate: 10, Burst: 10}, User: Limit{Rate: 4, Burst: 4}})
	got := allowN(lim, "u", "a", 3) + allowN(lim, "u", "b", 3)
	if got != 4 {
		t.Fatalf("two agents of one user: %d allowed, want 4", got)
	}
	// A refusal takes nothing: agent a still has 7 of its 10.
	c.advance(10 * time.Second)
	if n := allowN(lim, "u", "a", 20); n != 4 {
		t.Fatalf("user bucket binds: %d", n)
	}
	lim2, _ := newAt(t, Limits{Agent: Limit{Rate: 1, Burst: 2}, User: Limit{Rate: 100, Burst: 100}})
	allowN(lim2, "u", "a", 5)
	if n := allowN(lim2, "u", "b", 5); n != 2 {
		t.Fatalf("an empty agent bucket doesn't drain the user's: %d", n)
	}
}

func TestChargeAndTake(t *testing.T) {
	lim, c := newAt(t, Limits{Agent: Limit{Rate: 10, Burst: 10}})
	allowN(lim, "u", "a", 3)
	allowN(lim, "v", "b", 1)
	got := map[string]uint32{}
	for _, u := range lim.Take(nil) {
		got[u.User+"/"+u.Agent] = u.Tokens
	}
	if len(got) != 2 || got["u/a"] != 3 || got["v/b"] != 1 {
		t.Fatalf("take: %v", got)
	}
	if again := lim.Take(nil); len(again) != 0 {
		t.Fatalf("taken twice: %v", again)
	}
	// Another node used 15: this one goes 8 into debt, and pays it back.
	lim.Charge([]Usage{{User: "u", Agent: "a", Tokens: 15}})
	if n := allowN(lim, "u", "a", 5); n != 0 {
		t.Fatalf("in debt, %d allowed", n)
	}
	c.advance(time.Second) // -8 + 10 = 2
	if n := allowN(lim, "u", "a", 5); n != 2 {
		t.Fatalf("after paying back: %d allowed, want 2", n)
	}
	// Idle users whose buckets would be full again are forgotten, but
	// only once what they used has been reported.
	c.advance(time.Hour)
	if us := lim.Take(nil); len(us) != 1 || us[0].Tokens != 2 {
		t.Fatalf("unreported use: %v", us)
	}
	if users, _ := lim.Size(); users != 1 {
		t.Fatalf("forgotten before its use was reported")
	}
	lim.Take(nil)
	if users, agents := lim.Size(); users != 0 || agents != 0 {
		t.Fatalf("after an idle hour: %d users, %d agents", users, agents)
	}
}

func TestReportRoundTrip(t *testing.T) {
	s := &Syncer{node: "n1"}
	us := []Usage{{"u1", "a1", 3}, {"", "", 1}, {"üser", "agent-7", 1 << 31}}
	msg := s.header()
	for _, u := range us {
		msg = appendString(msg, u.User)
		msg = appendString(msg, u.Agent)
		msg = binary.AppendUvarint(msg, uint64(u.Tokens))
	}
	node, got, err := decode(msg)
	if err != nil || node != "n1" || fmt.Sprint(got) != fmt.Sprint(us) {
		t.Fatalf("%q %v %v", node, got, err)
	}
	for cut := 1; cut < len(msg); cut++ {
		if _, got, err := decode(msg[:cut]); err == nil && len(got) == len(us) {
			t.Fatalf("a report cut at %d read whole", cut)
		}
	}
}

// TestFleet: five nodes share one limit over NATS, each asked far more
// often than the limit allows. Together they must allow about the limit,
// not five times it.
func TestFleet(t *testing.T) {
	if testing.Short() {
		t.Skip("runs for seconds")
	}
	ns, err := natsembed.Start(natsembed.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ns.Close()
	const nodes, rate, burst = 5, 200.0, 20.0
	const run = 3 * time.Second
	var allowed atomic.Int64
	var syncers []*Syncer
	var wg sync.WaitGroup
	start := time.Now()
	for i := range nodes {
		nc, err := ns.Connect(nats.Name("node " + strconv.Itoa(i)))
		if err != nil {
			t.Fatal(err)
		}
		defer nc.Close()
		lim, err := New(Limits{Agent: Limit{Rate: rate, Burst: burst}})
		if err != nil {
			t.Fatal(err)
		}
		s, err := Sync(nc, lim, "test", 0)
		if err != nil {
			t.Fatal(err)
		}
		syncers = append(syncers, s)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Since(start) < run {
				if ok, _ := lim.Allow("u", "a"); ok {
					allowed.Add(1)
				}
				time.Sleep(200 * time.Microsecond) // ~5k asks a second per node
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	for _, s := range syncers {
		s.Close()
	}
	got := float64(allowed.Load())
	ideal := rate*elapsed + burst
	alone := nodes * ideal // what five unsynced nodes would allow
	t.Logf("%d nodes allowed %.0f in %.2fs: the limit is %.0f, unsynced they'd allow %.0f (%.0f%% of the limit)", nodes, got, elapsed, ideal, alone, 100*got/ideal)
	// Each node starts with a full burst and hears of the others up to a
	// sync late: allow for both, and nothing like five times the limit.
	if got < 0.9*rate*elapsed || got > ideal+nodes*burst+nodes*rate*2*SyncEvery.Seconds() {
		t.Fatalf("allowed %.0f, want about %.0f", got, ideal)
	}
	for i, s := range syncers {
		if st := s.Stats(); st.Received == 0 || st.Bad != 0 {
			t.Errorf("node %d: %+v", i, st)
		}
	}
}

func BenchmarkAllow(b *testing.B) {
	lim, err := New(Limits{Agent: Limit{Rate: 1e9, Burst: 1e9}, User: Limit{Rate: 1e9, Burst: 1e9}})
	if err != nil {
		b.Fatal(err)
	}
	users := make([]string, 10000)
	for i := range users {
		users[i] = "user-" + strconv.Itoa(i)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			lim.Allow(users[i%len(users)], "agent")
			i++
		}
	})
}

func TestLimitString(t *testing.T) {
	for in, want := range map[string]string{"10/s": "10/s:10", "600/m:50": "10/s:50", "1/m:5": "1/m:5", "30/h": "30/h:1", "90/m": "1.5/s:1.5"} {
		if l, _ := ParseLimit(in); l.String() != want {
			t.Errorf("%q: %q, want %q", in, l, want)
		}
	}
}

func TestSyncGroupNames(t *testing.T) {
	for _, g := range []string{"", "a.b", "*", ">", "a b", "calendar/eu"} {
		if _, err := Sync(nil, nil, g, 0); err == nil {
			t.Errorf("group %q accepted", g)
		}
	}
}

// BenchmarkReceive is what each node pays to apply other nodes' reports:
// per op, one user and agent used elsewhere in the last SyncEvery.
func BenchmarkReceive(b *testing.B) {
	lim, err := New(Limits{Agent: Limit{Rate: 10, Burst: 20}, User: Limit{Rate: 50, Burst: 100}})
	if err != nil {
		b.Fatal(err)
	}
	s := &Syncer{lim: lim, node: "other"}
	msg := s.header()
	const entries = 1000
	for i := range entries {
		msg = appendString(msg, "user-"+strconv.Itoa(i%300))
		msg = appendString(msg, "agent-"+strconv.Itoa(i))
		msg = binary.AppendUvarint(msg, 3)
	}
	s.node = "this"
	m := &nats.Msg{Data: msg}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N / entries {
		s.receive(m)
	}
	if s.bad.Load() != 0 {
		b.Fatal("bad report")
	}
}

func TestMemoryPerAgent(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates")
	}
	lim, err := New(Limits{Agent: Limit{Rate: 10, Burst: 20}, User: Limit{Rate: 50, Burst: 100}})
	if err != nil {
		t.Fatal(err)
	}
	const users, agents = 100_000, 5
	names := make([]string, users)
	for i := range names {
		names[i] = "user_" + strconv.Itoa(1e9+i)
	}
	agentNames := []string{"agent-1", "agent-2", "agent-3", "agent-4", "agent-5"}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for _, u := range names {
		for _, a := range agentNames[:agents] {
			lim.Allow(u, a)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	t.Logf("%d users with %d agents each: %.0f bytes per agent, names shared", users, agents, float64(after.HeapAlloc-before.HeapAlloc)/(users*agents))
	runtime.KeepAlive(lim)
}
