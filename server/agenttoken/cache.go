package agenttoken

import (
	"hash/maphash"
	"sync"
	"sync/atomic"
)

// The cache maps a token's hash to the claims found when it was checked. The
// hash only finds the entry: a hit also needs the whole token to match, so a
// collision can never hand one token's claims to another.
const shardCount = 256

type cache struct {
	seed     maphash.Seed
	perShard int
	shards   [shardCount]shard
}

type shard struct {
	mu sync.RWMutex
	m  map[uint64]*entry
	_  [32]byte // keep shards on separate cache lines
}

type entry struct {
	token  string
	claims Claims
	epoch  atomic.Uint64 // revocation epoch when last checked
}

func newCache(size int) *cache {
	c := &cache{seed: maphash.MakeSeed(), perShard: max(1, size/shardCount)}
	for i := range c.shards {
		c.shards[i].m = make(map[uint64]*entry)
	}
	return c
}

func (c *cache) get(h uint64, token string) *entry {
	s := &c.shards[h%shardCount]
	s.mu.RLock()
	e := s.m[h]
	s.mu.RUnlock()
	if e == nil || e.token != token {
		return nil
	}
	return e
}

func (c *cache) put(h uint64, e *entry, now int64) {
	s := &c.shards[h%shardCount]
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.m[h]; old != nil && old.token != e.token {
		return // a collision: keep the first, check the other every time
	}
	if len(s.m) >= c.perShard {
		for k, old := range s.m {
			if old.claims.ExpiresAt <= now {
				delete(s.m, k)
			}
		}
		// Still full: drop one at random (map order is random).
		for k := range s.m {
			if len(s.m) < c.perShard {
				break
			}
			delete(s.m, k)
		}
	}
	s.m[h] = e
}

// sweep drops entries that expired before cutoff.
func (c *cache) sweep(cutoff int64) {
	for i := range c.shards {
		s := &c.shards[i]
		s.mu.Lock()
		for k, e := range s.m {
			if e.claims.ExpiresAt <= cutoff {
				delete(s.m, k)
			}
		}
		s.mu.Unlock()
	}
}
