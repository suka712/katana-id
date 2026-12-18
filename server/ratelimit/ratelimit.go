// Package ratelimit caps how fast agents act: each agent of a user, and
// each user's agents together, get a token bucket.
//
// Every node decides locally, with no network call, so a check costs well
// under a microsecond. Nodes share what they used: every SyncEvery each
// publishes how many tokens each key took since the last time, and every
// other node takes as many from its own buckets. A bucket may go below
// zero, so use a node hears of late is still paid for: over time a fleet
// allows the limit, not the limit once per node. In the moment it can let
// more through: before nodes hear of each other, each may allow its own
// burst and a SyncEvery of the rate. Every node is then charged for it,
// so the fleet pays the excess back.
package ratelimit

import (
	"errors"
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limit is a token bucket: Rate tokens a second, holding at most Burst.
type Limit struct {
	Rate  float64
	Burst float64
}

// ParseLimit reads "10/s", "600/m" or "10/s:20" (rate, then burst; the
// burst defaults to one second's worth, at least 1).
func ParseLimit(s string) (Limit, error) {
	rate, burst, hasBurst := strings.Cut(s, ":")
	num, unit, ok := strings.Cut(rate, "/")
	if !ok {
		return Limit{}, fmt.Errorf("ratelimit: %q: want a rate like 10/s or 600/m", s)
	}
	n, err := strconv.ParseFloat(num, 64)
	if err != nil || n <= 0 {
		return Limit{}, fmt.Errorf("ratelimit: %q: the rate must be a positive number", s)
	}
	per := map[string]float64{"s": 1, "m": 60, "h": 3600}[unit]
	if per == 0 {
		return Limit{}, fmt.Errorf("ratelimit: %q: the unit is s, m or h", s)
	}
	l := Limit{Rate: n / per, Burst: max(1, n/per)}
	if hasBurst {
		if l.Burst, err = strconv.ParseFloat(burst, 64); err != nil || l.Burst < 1 {
			return Limit{}, fmt.Errorf("ratelimit: %q: the burst must be a number, at least 1", s)
		}
	}
	return l, nil
}

// String writes the limit as ParseLimit reads it, in the largest unit
// that gives at least 1 a unit.
func (l Limit) String() string {
	n, unit := l.Rate, "s"
	if n < 1 {
		n, unit = n*60, "m"
	}
	if n < 1 {
		n, unit = n*60, "h"
	}
	return strconv.FormatFloat(math.Round(n*1e6)/1e6, 'f', -1, 64) + "/" + unit + ":" + strconv.FormatFloat(l.Burst, 'f', -1, 64)
}

// Limits are the buckets every request draws from. A zero Limit is no limit.
type Limits struct {
	Agent Limit // each agent acting for each user
	User  Limit // all of one user's agents together
}

// Limiter holds the buckets. It is safe for concurrent use.
type Limiter struct {
	limits Limits
	seed   maphash.Seed
	shards []shard
	now    func() time.Time
}

type shard struct {
	mu    sync.Mutex
	users map[string]*userState
	_     [40]byte
}

type userState struct {
	bucket
	agents map[string]*bucket
}

type bucket struct {
	tokens float64
	at     int64  // unix ns of the last refill
	used   uint32 // tokens taken here since the last report
}

func (b *bucket) refill(l Limit, now int64) {
	if b.at == 0 {
		b.tokens, b.at = l.Burst, now
		return
	}
	if now > b.at {
		b.tokens = min(l.Burst, b.tokens+l.Rate*float64(now-b.at)/1e9)
		b.at = now
	}
}

// wait is how long until the bucket holds a whole token.
func (b *bucket) wait(l Limit) time.Duration {
	return time.Duration(math.Ceil((1 - b.tokens) / l.Rate * 1e9))
}

// New makes a limiter. At least one of the limits must be set.
func New(l Limits) (*Limiter, error) {
	if l.Agent.Rate <= 0 && l.User.Rate <= 0 {
		return nil, errors.New("ratelimit: no limit set")
	}
	lim := &Limiter{limits: l, seed: maphash.MakeSeed(), shards: make([]shard, 64), now: time.Now}
	for i := range lim.shards {
		lim.shards[i].users = map[string]*userState{}
	}
	return lim, nil
}

// Limits returns the limits in force.
func (lim *Limiter) Limits() Limits { return lim.limits }

func (lim *Limiter) shard(user string) *shard {
	return &lim.shards[maphash.String(lim.seed, user)%uint64(len(lim.shards))]
}

// Allow takes a token from the agent's bucket and from the user's. If
// either is empty it takes none, and says how long until both would allow.
func (lim *Limiter) Allow(user, agent string) (bool, time.Duration) {
	now := lim.now().UnixNano()
	s := lim.shard(user)
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[user]
	if u == nil {
		u = &userState{agents: map[string]*bucket{}}
		s.users[user] = u
	}
	a := u.agents[agent]
	if a == nil {
		a = &bucket{}
		u.agents[agent] = a
	}
	var wait time.Duration
	if lim.limits.User.Rate > 0 {
		u.refill(lim.limits.User, now)
		if u.tokens < 1 {
			wait = u.wait(lim.limits.User)
		}
	}
	if lim.limits.Agent.Rate > 0 {
		a.refill(lim.limits.Agent, now)
		if a.tokens < 1 {
			wait = max(wait, a.wait(lim.limits.Agent))
		}
	}
	if wait > 0 {
		return false, wait
	}
	u.tokens--
	a.tokens--
	a.used++
	return true, 0
}

// Usage is what one agent of one user took.
type Usage struct {
	User, Agent string
	Tokens      uint32
}

// Take empties the record of tokens taken since the last Take, for a
// node to report, and forgets users idle long enough that their buckets
// are full again.
func (lim *Limiter) Take(into []Usage) []Usage {
	now := lim.now().UnixNano()
	for i := range lim.shards {
		s := &lim.shards[i]
		s.mu.Lock()
		for user, u := range s.users {
			for agent, a := range u.agents {
				if a.used > 0 {
					into = append(into, Usage{User: user, Agent: agent, Tokens: a.used})
					a.used = 0
				} else if lim.full(a, lim.limits.Agent, now) {
					delete(u.agents, agent)
				}
			}
			if len(u.agents) == 0 && lim.full(&u.bucket, lim.limits.User, now) {
				delete(s.users, user)
			}
		}
		s.mu.Unlock()
	}
	return into
}

// full: the bucket would be full by now, so forgetting it changes nothing.
func (lim *Limiter) full(b *bucket, l Limit, now int64) bool {
	if l.Rate <= 0 {
		return true
	}
	return b.tokens+l.Rate*float64(now-b.at)/1e9 >= l.Burst
}

// Charge takes tokens another node used from the buckets here.
func (lim *Limiter) Charge(us []Usage) {
	now := lim.now().UnixNano()
	for _, x := range us {
		lim.charge([]byte(x.User), []byte(x.Agent), x.Tokens, now)
	}
}

// charge takes names as bytes so that, for buckets that exist, applying a
// report allocates nothing: m[string(b)] doesn't copy b.
func (lim *Limiter) charge(user, agent []byte, tokens uint32, now int64) {
	s := &lim.shards[maphash.Bytes(lim.seed, user)%uint64(len(lim.shards))]
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[string(user)]
	if u == nil {
		u = &userState{agents: map[string]*bucket{}}
		s.users[string(user)] = u
	}
	a := u.agents[string(agent)]
	if a == nil {
		a = &bucket{}
		u.agents[string(agent)] = a
	}
	n := float64(tokens)
	if lim.limits.User.Rate > 0 {
		u.refill(lim.limits.User, now)
		u.tokens -= n
	}
	if lim.limits.Agent.Rate > 0 {
		a.refill(lim.limits.Agent, now)
		a.tokens -= n
	}
}

// Size is how many users and agents have buckets now.
func (lim *Limiter) Size() (users, agents int) {
	for i := range lim.shards {
		s := &lim.shards[i]
		s.mu.Lock()
		users += len(s.users)
		for _, u := range s.users {
			agents += len(u.agents)
		}
		s.mu.Unlock()
	}
	return users, agents
}
