// Package limits counts callers against rate limits.
//
// Counts live in Redis, so that every replica of the server counts together,
// or in memory for a server that runs alone. When Redis can't be reached each
// replica counts for itself until it is back: limits get looser, but nobody is
// turned away because of it.
package limits

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// A Limit lets a caller through Max times per Window. The window slides: the
// previous one still counts, for as much of it as the sliding window covers.
type Limit struct {
	Name   string // keeps its counts apart from other limits'
	Max    int
	Window time.Duration
}

// For is this limit, counted against one caller.
func (l Limit) For(who string) Count { return Count{l, who} }

// Count is one caller's count against one limit.
type Count struct {
	Limit
	Who string
}

// key names the count in Redis. The caller is hashed: it may be an email
// address or an IP.
func (c Count) key() string {
	sum := sha256.Sum256([]byte(c.Who))
	return "katana:limit:" + c.Name + ":" + base64.RawURLEncoding.EncodeToString(sum[:16])
}

// Limiter counts callers. Its methods are safe for concurrent use.
type Limiter struct {
	rdb   *redis.Client // nil: in memory only
	local memory
	// Redis is left alone until then, in Unix nanoseconds, after it failed.
	retryAt atomic.Int64
	alone   atomic.Uint64

	// Refused, if set, hears the name of the limit behind each refusal.
	Refused func(limit string)

	now func() time.Time // for tests; nil: this machine's clock, or Redis's
}

const (
	redisTimeout = 100 * time.Millisecond // a healthy one answers in well under 1 ms
	redisRetry   = time.Second
)

// New counts in Redis, or in memory if rdb is nil.
func New(rdb *redis.Client) *Limiter {
	return &Limiter{rdb: rdb, local: memory{counts: map[string]*window{}}}
}

// Alone is how many times this replica had to count for itself because Redis
// didn't answer.
func (l *Limiter) Alone() uint64 { return l.alone.Load() }

// Take counts n against every one of counts, or against none of them if that
// would put any over its limit.
func (l *Limiter) Take(ctx context.Context, n int, counts ...Count) Result {
	used, now, ok := l.take(ctx, n, counts)
	res := Result{OK: ok, n: n}
	for i, c := range counts {
		left := c.Max - used[i]
		if ok {
			left -= n
		}
		if i == 0 || left < res.Remaining {
			res.Limit, res.Remaining = c.Limit, left
		}
	}
	res.Remaining = max(0, res.Remaining)
	res.Reset = now.Truncate(res.Limit.Window).Add(res.Limit.Window)
	if !ok && l.Refused != nil {
		l.Refused(res.Limit.Name)
	}
	return res
}

func (l *Limiter) take(ctx context.Context, n int, counts []Count) (used []int, now time.Time, ok bool) {
	if l.rdb != nil {
		if time.Now().UnixNano() >= l.retryAt.Load() {
			used, now, ok, err := l.takeShared(ctx, n, counts)
			if err == nil {
				return used, now, ok
			}
			l.retryAt.Store(time.Now().Add(redisRetry).UnixNano())
			slog.WarnContext(ctx, "limits: Redis didn't answer; counting alone for a second", "err", err)
		}
		l.alone.Add(1)
	}
	now = time.Now()
	if l.now != nil {
		now = l.now()
	}
	used, ok = l.local.take(now, n, counts)
	return used, now, ok
}

// Result is what Take decided, told by the limit with the least left.
type Result struct {
	OK        bool
	Limit     Limit
	Remaining int
	Reset     time.Time // when the limit's current window ends

	n int
}

// Header writes the X-RateLimit headers, and Retry-After on a refusal.
func (r Result) Header(h http.Header) {
	h.Set("X-RateLimit-Limit", strconv.Itoa(r.Limit.Max))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(r.Remaining))
	h.Set("X-RateLimit-Reset", strconv.FormatInt(r.Reset.Unix(), 10))
	if r.n > 1 {
		h.Set("X-RateLimit-Increment", strconv.Itoa(r.n))
	}
	if !r.OK {
		h.Set("Retry-After", strconv.Itoa(int(r.Limit.Window.Seconds())))
	}
}

// Exceeded counts n requests or items, writes the headers and reports
// whether the caller is over. The answer itself is up to the handler.
func (l *Limiter) Exceeded(w http.ResponseWriter, r *http.Request, n int, counts ...Count) bool {
	res := l.Take(r.Context(), n, counts...)
	res.Header(w.Header())
	return !res.OK
}

// Middleware limits requests by what who makes of them.
func (l *Limiter) Middleware(limit Limit, who func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if l.Exceeded(w, r, 1, limit.For(who(r))) {
				http.Error(w, http.StatusText(http.StatusTooManyRequests), http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// memory counts in this process. script does the same in Redis: change them
// together (TestSameAnswers holds them to it).
type memory struct {
	mu     sync.Mutex
	counts map[string]*window
	swept  time.Time
}

// window is one count: the current window's, and the one before it.
type window struct {
	at       int64 // which window, counting from 1970
	n, prev  int
	forgetAt time.Time
}

func (m *memory) take(now time.Time, n int, counts []Count) (used []int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	used, ok = make([]int, len(counts)), true
	next := make([]window, len(counts))
	for i, c := range counts {
		size := c.Window.Milliseconds()
		at, into := now.UnixMilli()/size, now.UnixMilli()%size
		var w window
		if was := m.counts[c.key()]; was != nil {
			switch was.at {
			case at:
				w = *was
			case at - 1:
				w.prev = was.n
			}
		}
		used[i] = int(math.Floor(float64(w.prev)*float64(size-into)/float64(size) + float64(w.n) + 0.5))
		ok = ok && used[i]+n <= c.Max
		next[i] = window{at, w.n + n, w.prev, now.Add(2 * c.Window)}
	}
	if ok {
		for i, c := range counts {
			m.counts[c.key()] = &next[i]
		}
	}
	return used, ok
}

func (m *memory) sweep(now time.Time) {
	if now.Sub(m.swept) < time.Minute {
		return
	}
	m.swept = now
	for k, w := range m.counts {
		if now.After(w.forgetAt) {
			delete(m.counts, k)
		}
	}
}

// script is memory.take in one atomic step, on Redis's own clock so that the
// replicas' clocks don't matter. It takes several keys at once, which a Redis
// Cluster would refuse; one primary with replicas is what Katana expects.
//
// ARGV: how many to count, the time in ms (0: Redis's), then each key's
// limit and window in ms. It returns 1 or 0, the time, and what each key had
// used before.
var script = redis.NewScript(`
local n, now = tonumber(ARGV[1]), tonumber(ARGV[2])
if now == 0 then
  local t = redis.call('TIME')
  now = t[1] * 1000 + math.floor(t[2] / 1000)
end
local out, new = {1, now}, {}
for i, key in ipairs(KEYS) do
  local limit, size = tonumber(ARGV[2 * i + 1]), tonumber(ARGV[2 * i + 2])
  local at, into = math.floor(now / size), now % size
  local was = redis.call('HMGET', key, 'at', 'n', 'prev')
  local n_, prev, was_at = 0, 0, tonumber(was[1])
  if was_at == at then
    n_, prev = tonumber(was[2]), tonumber(was[3])
  elseif was_at == at - 1 then
    prev = tonumber(was[2])
  end
  local used = math.floor(prev * (size - into) / size + n_ + 0.5)
  if used + n > limit then out[1] = 0 end
  out[i + 2] = used
  new[i] = {at, n_ + n, prev, 2 * size}
end
if out[1] == 1 then
  for i, key in ipairs(KEYS) do
    redis.call('HSET', key, 'at', new[i][1], 'n', new[i][2], 'prev', new[i][3])
    redis.call('PEXPIRE', key, new[i][4])
  end
end
return out
`)

func (l *Limiter) takeShared(ctx context.Context, n int, counts []Count) (used []int, now time.Time, ok bool, err error) {
	keys, args := make([]string, len(counts)), []any{n, 0}
	if l.now != nil {
		args[1] = l.now().UnixMilli()
	}
	for i, c := range counts {
		keys[i] = c.key()
		args = append(args, c.Max, c.Window.Milliseconds())
	}
	// A client that hangs up is no reason to think Redis is down.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), redisTimeout)
	defer cancel()
	out, err := script.Run(ctx, l.rdb, keys, args...).Int64Slice()
	if err != nil {
		return nil, now, false, err
	}
	used = make([]int, len(counts))
	for i := range used {
		used[i] = int(out[i+2])
	}
	return used, time.UnixMilli(out[1]), out[0] == 1, nil
}
