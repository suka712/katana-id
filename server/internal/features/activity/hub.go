// Package activity shows each user what their agents are doing, as it
// happens: tokens issued and refused, checks and policy decisions, and
// revocations. It is what the console's live view reads.
//
// A Hub keeps each user's latest events in memory and hands new ones to
// whoever is watching. It is not the audit log: it forgets on restart, and
// keeps only the last Keep events of users seen in the last hour. History
// is in ClickHouse (package audit).
package activity

import (
	"hash/maphash"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.com/nauri/katana-id/server/audit"
)

// Defaults for a Hub.
const (
	Keep        = 50    // events kept per user
	MaxUsers    = 2_000 // users kept, about 30 MB when full; the quietest go first
	MaxWatchers = 5     // live views per user
	idleAfter   = time.Hour
	watchBuffer = 256
)

// Hub holds recent events by user. It is safe for concurrent use; Add
// never blocks.
type Hub struct {
	seed   maphash.Seed
	shards [16]hubShard
	now    func() time.Time
}

type hubShard struct {
	mu    sync.Mutex
	users map[string]*feed
}

type feed struct {
	recent   [Keep]audit.Event
	next, n  int
	watchers map[*Watch]struct{}
	seen     time.Time
}

// Watch is one live view of a user's events.
type Watch struct {
	// C carries each new event. If the viewer falls 256 behind, events are
	// skipped and counted in Dropped instead of holding anything up.
	C       chan audit.Event
	dropped atomic.Int64
	user    string
	hub     *Hub
}

// Dropped returns how many events were skipped since the last call.
func (w *Watch) Dropped() int64 { return w.dropped.Swap(0) }

// NewHub makes an empty hub.
func NewHub() *Hub {
	h := &Hub{seed: maphash.MakeSeed(), now: time.Now}
	for i := range h.shards {
		h.shards[i].users = map[string]*feed{}
	}
	return h
}

func (h *Hub) shard(user string) *hubShard {
	return &h.shards[maphash.String(h.seed, user)%uint64(len(h.shards))]
}

// Add keeps e for its user and hands it to whoever watches them. Events
// with no user are ignored: nobody could be shown them.
func (h *Hub) Add(e audit.Event) {
	if e.User == "" {
		return
	}
	if e.Time.IsZero() {
		e.Time = h.now()
	}
	for _, f := range []*string{&e.Outcome, &e.User, &e.Agent, &e.Audience, &e.Action, &e.Rule, &e.Task, &e.TokenID} {
		if len(*f) > audit.MaxField {
			*f = (*f)[:audit.MaxField] // as the audit log does
		}
	}
	s := h.shard(e.User)
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.users[e.User]
	if f == nil {
		if len(s.users) >= MaxUsers/len(h.shards) {
			s.evict(h.now())
		}
		f = &feed{}
		s.users[e.User] = f
	}
	f.recent[f.next] = e
	f.next = (f.next + 1) % Keep
	f.n = min(f.n+1, Keep)
	f.seen = h.now()
	for w := range f.watchers {
		select {
		case w.C <- e:
		default:
			w.dropped.Add(1)
		}
	}
}

// evict makes room: users idle for an hour go, or failing that the
// quietest tenth. Users being watched stay.
func (s *hubShard) evict(now time.Time) {
	before := len(s.users)
	for u, f := range s.users {
		if len(f.watchers) == 0 && now.Sub(f.seen) > idleAfter {
			delete(s.users, u)
		}
	}
	if len(s.users) < before {
		return
	}
	type entry struct {
		user string
		seen time.Time
	}
	var quiet []entry
	for u, f := range s.users {
		if len(f.watchers) == 0 {
			quiet = append(quiet, entry{u, f.seen})
		}
	}
	// Rare, and over at most MaxUsers/16. Exactly a tenth goes, even when
	// many were last seen at the same moment.
	slices.SortFunc(quiet, func(a, b entry) int { return a.seen.Compare(b.seen) })
	for _, e := range quiet[:min(len(quiet), max(1, len(quiet)/10))] {
		delete(s.users, e.user)
	}
}

// Recent returns the user's kept events, oldest first.
func (h *Hub) Recent(user string) []audit.Event {
	s := h.shard(user)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.users[user].list()
}

func (f *feed) list() []audit.Event {
	if f == nil {
		return nil
	}
	out := make([]audit.Event, 0, f.n)
	for i := range f.n {
		out = append(out, f.recent[(f.next-f.n+i+Keep)%Keep])
	}
	return out
}

// Watch starts a live view of the user's events: the ones kept so far,
// oldest first, then every new one on w.C. It returns nil if the user
// already has MaxWatchers. Stop the view with Close.
func (h *Hub) Watch(user string) (recent []audit.Event, w *Watch) {
	s := h.shard(user)
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.users[user]
	if f == nil {
		f = &feed{seen: h.now()}
		s.users[user] = f
	}
	if len(f.watchers) >= MaxWatchers {
		return nil, nil
	}
	if f.watchers == nil {
		f.watchers = map[*Watch]struct{}{}
	}
	w = &Watch{C: make(chan audit.Event, watchBuffer), user: user, hub: h}
	f.watchers[w] = struct{}{}
	return f.list(), w
}

// Close ends the view. C is not closed: stop reading it.
func (w *Watch) Close() {
	s := w.hub.shard(w.user)
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.users[w.user]; f != nil {
		delete(f.watchers, w)
		f.seen = w.hub.now() // kept another hour from now
	}
}

// Size is how many users have events or viewers.
func (h *Hub) Size() int {
	n := 0
	for i := range h.shards {
		s := &h.shards[i]
		s.mu.Lock()
		n += len(s.users)
		s.mu.Unlock()
	}
	return n
}
