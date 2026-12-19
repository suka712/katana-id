package activity

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// Item is one event as the console sees it. The user is whoever asked.
type Item struct {
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`    // issue, verify, decide or revoke
	Outcome  string    `json:"outcome"` // ok, or why not
	Agent    string    `json:"agent,omitempty"`
	Audience string    `json:"audience,omitempty"`
	Action   string    `json:"action,omitempty"`
	Rule     string    `json:"rule,omitempty"`
	Task     string    `json:"task,omitempty"`
	TokenID  string    `json:"token_id,omitempty"`
}

// ItemOf turns an event into what the console shows.
func ItemOf(e audit.Event) Item {
	return Item{Time: e.Time.UTC(), Kind: audit.Kinds[e.Kind], Outcome: e.Outcome, Agent: e.Agent, Audience: e.Audience, Action: e.Action, Rule: e.Rule, Task: e.Task, TokenID: e.TokenID}
}

// keepalive is how often a quiet stream sends a comment, so proxies and
// load balancers don't take it for dead.
const keepalive = 15 * time.Second

// Handler serves GET /v1/activity: the signed-in user's recent events as
// JSON ({"events":[...]}, oldest first), or, to a client that accepts
// text/event-stream (a browser's EventSource), those and then each new
// one as it happens.
//
// user names the signed-in user as token subjects do; ok is false when no
// one is signed in.
func Handler(h *Hub, user func(*http.Request) (id string, ok bool, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id, ok, err := user(r)
		if err != nil {
			log.Printf("activity: %v", err)
			httputil.NewProblem(http.StatusInternalServerError, "internal_error", "Something went wrong on our side. Try again.").Write(w, httputil.NewRequestID())
			return
		}
		if !ok {
			httputil.NewProblem(http.StatusUnauthorized, "unauthorized", "Sign in to see your agents' activity.").Write(w, httputil.NewRequestID())
			return
		}
		if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			events := h.Recent(id)
			items := make([]Item, len(events))
			for i, e := range events {
				items[i] = ItemOf(e)
			}
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"events": items})
			return
		}
		stream(w, r, h, id)
	}
}

func stream(w http.ResponseWriter, r *http.Request, h *Hub, user string) {
	recent, watch := h.Watch(user)
	if watch == nil {
		httputil.NewProblem(http.StatusTooManyRequests, "too_many_views", "Close another live view of your agents first.").Write(w, httputil.NewRequestID())
		return
	}
	defer watch.Close()
	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(time.Time{}) // a stream outlives any server write timeout
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(event string, v any) bool {
		b, _ := json.Marshal(v)
		_, err := w.Write([]byte("event: " + event + "\ndata: " + string(b) + "\n\n"))
		return err == nil
	}
	w.Write([]byte("retry: 3000\n\n"))
	for _, e := range recent {
		if !send("activity", ItemOf(e)) {
			return
		}
	}
	if rc.Flush() != nil {
		return
	}
	tick := time.NewTicker(keepalive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-watch.C:
			if n := watch.Dropped(); n > 0 && !send("dropped", map[string]int64{"count": n}) {
				return
			}
			if !send("activity", ItemOf(e)) {
				return
			}
		drain: // send what else is waiting in one flush
			for {
				select {
				case e := <-watch.C:
					if !send("activity", ItemOf(e)) {
						return
					}
				default:
					break drain
				}
			}
		case <-tick.C:
			if n := watch.Dropped(); n > 0 {
				send("dropped", map[string]int64{"count": n})
			}
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}
