package agenttoken

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// GrantCache keeps the grants a store returns for a short while, so that most
// token exchanges skip the store: for Katana's API, a database round trip.
// Lookups that fail are not kept.
//
// A kept copy can still be exchanged for tokens after its grant is revoked,
// until the copy is dropped. Two things make that harmless:
//
//   - Forget drops the copy. Call it when the revocation is made and when it
//     is heard on the revocation bus, so in practice no copy outlives the
//     revocation by more than the bus's delay.
//   - The revocation carries the cutoff Cutoff returns instead of the time it
//     was made: every token issued from the grant until no copy can be left is
//     refused by every verifier that has the revocation. A grant is never
//     restored, so this refuses only tokens that shouldn't exist.
type GrantCache struct {
	store    GrantStore
	maxAge   time.Duration
	perShard int
	now      func() time.Time
	shards   [grantShards]grantShard

	goneMu sync.Mutex
	gone   map[string]time.Time // forgotten grant id → until no lookup begun before can still be kept

	hits, misses atomic.Uint64
}

const grantShards = 16

// grantMargin is added to a cutoff for what a cache can't see: a lookup that
// began before the revocation and read the grant just before it was stored,
// and the clocks of the nodes that issue and revoke.
const grantMargin = 5 * time.Second

type grantShard struct {
	mu    sync.Mutex
	bySum map[[32]byte]keptGrant
	ids   map[string][32]byte
}

type keptGrant struct {
	g     Grant
	until time.Time
}

// NewGrantCache keeps up to size grants from store, each for up to maxAge and
// never past its expiry.
func NewGrantCache(store GrantStore, maxAge time.Duration, size int) *GrantCache {
	c := &GrantCache{store: store, maxAge: maxAge, perShard: max(1, size/grantShards), now: time.Now, gone: map[string]time.Time{}}
	for i := range c.shards {
		c.shards[i] = grantShard{bySum: map[[32]byte]keptGrant{}, ids: map[string][32]byte{}}
	}
	return c
}

// LookupGrant returns a kept copy when there's one young enough, and asks the
// store otherwise. The grant's lists are shared between callers: read them,
// don't change them.
func (c *GrantCache) LookupGrant(ctx context.Context, secret string) (Grant, error) {
	sum := HashGrantSecret(secret)
	s := &c.shards[sum[0]%grantShards]
	now := c.now()
	s.mu.Lock()
	k, ok := s.bySum[sum]
	s.mu.Unlock()
	if ok && now.Before(k.until) {
		c.hits.Add(1)
		return k.g, nil
	}
	c.misses.Add(1)
	g, err := c.store.LookupGrant(ctx, secret)
	if err != nil {
		if ok && errors.Is(err, ErrUnknownGrant) {
			s.drop(sum)
		}
		return g, err
	}
	until := now.Add(c.maxAge) // from before the lookup: the copy may be that old
	if g.ExpiresAt.Before(until) {
		until = g.ExpiresAt
	}
	c.goneMu.Lock()
	_, forgotten := c.gone[g.ID]
	c.goneMu.Unlock()
	if forgotten || !now.Before(until) {
		return g, nil // revoked while we looked: don't keep it
	}
	s.mu.Lock()
	if len(s.bySum) >= c.perShard {
		s.evict(now, c.perShard)
	}
	s.bySum[sum] = keptGrant{g: g, until: until}
	s.ids[g.ID] = sum
	s.mu.Unlock()
	return g, nil
}

// Forget drops the grant's copy, if one is kept, and any copy of it a lookup
// already under way would keep.
func (c *GrantCache) Forget(grantID string) {
	now := c.now()
	c.goneMu.Lock()
	for id, until := range c.gone {
		if !now.Before(until) {
			delete(c.gone, id)
		}
	}
	c.gone[grantID] = now.Add(c.maxAge + grantMargin)
	c.goneMu.Unlock()
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		if sum, ok := s.ids[grantID]; ok {
			delete(s.bySum, sum)
			delete(s.ids, grantID)
		}
		s.mu.Unlock()
	}
}

// Cutoff is the time a grant revocation made at t must carry: no token from
// the grant issued until then is accepted. Pass its Unix seconds as
// Revocation.At.
func (c *GrantCache) Cutoff(t time.Time) time.Time { return t.Add(c.maxAge + grantMargin) }

// Size is how many grants are kept.
func (c *GrantCache) Size() int {
	n := 0
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		n += len(s.bySum)
		s.mu.Unlock()
	}
	return n
}

// Stats reports lookups answered from a copy and lookups that went to the
// store, since the cache was made.
func (c *GrantCache) Stats() (hits, misses uint64) { return c.hits.Load(), c.misses.Load() }

func (s *grantShard) drop(sum [32]byte) {
	s.mu.Lock()
	if k, ok := s.bySum[sum]; ok {
		delete(s.bySum, sum)
		delete(s.ids, k.g.ID)
	}
	s.mu.Unlock()
}

// evict makes room: copies too old to use first, then arbitrary ones until an
// eighth of the shard is free. The caller holds s.mu.
func (s *grantShard) evict(now time.Time, limit int) {
	for sum, k := range s.bySum {
		if !now.Before(k.until) {
			delete(s.bySum, sum)
			delete(s.ids, k.g.ID)
		}
	}
	for sum, k := range s.bySum { // map order is random enough to pick victims
		if len(s.bySum) <= limit-limit/8-1 {
			break
		}
		delete(s.bySum, sum)
		delete(s.ids, k.g.ID)
	}
}
