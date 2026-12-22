package revbus

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// Feed serves revocations over HTTP, for verifiers that can reach neither
// NATS nor Redis: a tool outside Katana's network, anywhere HTTPS goes. It is
// public, like the keys, so what each revocation names is hidden
// (agenttoken.Revocation.Hidden).
//
// The answer is a stream of server-sent events that doesn't end: every
// revocation that still matters, a "ready" event, then each new one as it
// comes. A comment every few seconds shows that the connection lives.
type Feed struct {
	// Client names who is asking, such as by IP, to cap how many connections
	// one may hold. nil: no cap for each.
	Client func(*http.Request) string

	mu      sync.Mutex
	log     []feedEntry // the last Retention's, oldest first
	first   int         // the number of log[0], counting from the first ever
	ids     map[string]bool
	news    chan struct{} // closed when something is added
	clients map[string]int
	open    int
	closed  bool
}

type feedEntry struct {
	id    string
	added time.Time
	event []byte
}

const (
	feedBeat      = 5 * time.Second
	feedMax       = 10000 // connections, for each replica
	feedMaxClient = 100
)

// Add puts r on the feed. An id it has seen is dropped.
func (f *Feed) Add(r agenttoken.Revocation) {
	data, err := json.Marshal(r.Hidden())
	if err != nil {
		slog.Error("revbus: feed", "id", r.ID, "err", err)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ids[r.ID] {
		return
	}
	if f.ids == nil {
		f.ids = map[string]bool{}
	}
	now := time.Now()
	old := 0
	for old < len(f.log) && now.Sub(f.log[old].added) > Retention {
		delete(f.ids, f.log[old].id)
		old++
	}
	f.log, f.first = f.log[old:], f.first+old
	f.log = append(f.log, feedEntry{r.ID, now, []byte("data: " + string(data) + "\n\n")})
	f.ids[r.ID] = true
	f.wake()
}

// Close ends every connection, so that the server can stop. The verifiers
// connect again, to another replica.
func (f *Feed) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	f.wake()
}

// Open is how many verifiers are connected.
func (f *Feed) Open() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.open
}

func (f *Feed) wake() {
	if f.news != nil {
		close(f.news)
		f.news = nil
	}
}

// after returns the events from number next on, what to wait for if there are
// none, and false if the connection should end: the feed is closed, or it has
// already forgotten some of them.
func (f *Feed) after(next int) (events []feedEntry, news <-chan struct{}, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || next < f.first {
		return nil, nil, false
	}
	if f.news == nil {
		f.news = make(chan struct{})
	}
	return f.log[next-f.first:], f.news, true
}

// enter counts a connection in, and returns the number of the first event.
func (f *Feed) enter(client string) (first int, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.open >= feedMax || client != "" && f.clients[client] >= feedMaxClient {
		return 0, false
	}
	if f.clients == nil {
		f.clients = map[string]int{}
	}
	f.open++
	f.clients[client]++
	return f.first, true
}

func (f *Feed) leave(client string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.open--
	if f.clients[client]--; f.clients[client] == 0 {
		delete(f.clients, client)
	}
}

func (f *Feed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var client string
	if f.Client != nil {
		client = f.Client(r)
	}
	next, ok := f.enter(client)
	if !ok {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}
	defer f.leave(client)

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx would hold events back
	rc := http.NewResponseController(w)
	beat := time.NewTicker(feedBeat)
	defer beat.Stop()

	ready := false
	for {
		events, news, ok := f.after(next)
		if !ok {
			return
		}
		rc.SetWriteDeadline(time.Now().Add(2 * feedBeat)) // for a reader that is gone, or stuck
		for _, e := range events {
			if _, err := w.Write(e.event); err != nil {
				return
			}
		}
		next += len(events)
		if !ready {
			ready = true
			w.Write([]byte("event: ready\ndata: {}\n\n"))
		} else if len(events) == 0 {
			w.Write([]byte(":\n\n"))
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-news:
		case <-beat.C:
		case <-r.Context().Done():
			return
		}
	}
}
