package activity

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/audit"
)

func ev(user, action string) audit.Event {
	return audit.Event{Kind: audit.KindDecide, Outcome: "ok", User: user, Agent: "scheduler-7", Action: action}
}

func actions(es []audit.Event) string {
	var s []string
	for _, e := range es {
		s = append(s, e.Action)
	}
	return strings.Join(s, " ")
}

func TestHubKeepsTheLatest(t *testing.T) {
	h := NewHub()
	for i := range Keep + 3 {
		h.Add(ev("u1", strconv.Itoa(i)))
	}
	h.Add(ev("u2", "other"))
	h.Add(audit.Event{Kind: audit.KindVerify, Outcome: "malformed"}) // no user: nobody to show
	got := h.Recent("u1")
	if len(got) != Keep || got[0].Action != "3" || got[Keep-1].Action != strconv.Itoa(Keep+2) {
		t.Fatalf("kept %d, first %q, last %q", len(got), got[0].Action, got[len(got)-1].Action)
	}
	if got[0].Time.IsZero() {
		t.Fatal("events without a time are stamped")
	}
	if actions(h.Recent("u2")) != "other" || h.Recent("nobody") != nil || h.Size() != 2 {
		t.Fatalf("u2 %v, size %d", h.Recent("u2"), h.Size())
	}
	h.Add(audit.Event{User: "u3", Action: strings.Repeat("x", audit.MaxField+100)})
	if len(h.Recent("u3")[0].Action) != audit.MaxField {
		t.Fatal("long fields are cut as the audit log cuts them")
	}
}

func TestHubWatch(t *testing.T) {
	h := NewHub()
	h.Add(ev("u1", "before"))
	recent, w := h.Watch("u1")
	if actions(recent) != "before" {
		t.Fatalf("recent: %v", recent)
	}
	h.Add(ev("u1", "after"))
	h.Add(ev("u2", "not yours"))
	if e := <-w.C; e.Action != "after" {
		t.Fatalf("got %q", e.Action)
	}
	select {
	case e := <-w.C:
		t.Fatalf("another user's event: %v", e)
	default:
	}
	// A viewer that stops reading holds nothing up; what it missed is counted.
	for i := range watchBuffer + 10 {
		h.Add(ev("u1", strconv.Itoa(i)))
	}
	if n := w.Dropped(); n != 10 {
		t.Fatalf("dropped %d, want 10", n)
	}
	if w.Dropped() != 0 {
		t.Fatal("Dropped counts since the last call")
	}
	for len(w.C) > 0 {
		<-w.C
	}
	w.Close()
	h.Add(ev("u1", "closed"))
	if len(w.C) != 0 {
		t.Fatal("a closed view still gets events")
	}

	var ws []*Watch
	for range MaxWatchers {
		_, w := h.Watch("u4")
		if w == nil {
			t.Fatal("refused under the limit")
		}
		ws = append(ws, w)
	}
	if _, w := h.Watch("u4"); w != nil {
		t.Fatal("more than MaxWatchers")
	}
	ws[0].Close()
	if _, w := h.Watch("u4"); w == nil {
		t.Fatal("a closed view frees its place")
	}
}

func TestHubEvicts(t *testing.T) {
	h := NewHub()
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }
	_, watched := h.Watch("watched")
	defer watched.Close()
	for i := range MaxUsers * 2 {
		now = now.Add(time.Millisecond)
		h.Add(ev("u"+strconv.Itoa(i), "x"))
	}
	if n := h.Size(); n > MaxUsers {
		t.Fatalf("%d users kept, max %d", n, MaxUsers)
	}
	if h.Recent("u"+strconv.Itoa(MaxUsers*2-1)) == nil {
		t.Fatal("the newest user was evicted")
	}
	if h.Recent("u0") != nil {
		t.Fatal("the oldest user is still kept")
	}
	h.Add(ev("watched", "still here"))
	if actions(h.Recent("watched")) != "still here" {
		t.Fatal("a watched user was evicted")
	}
	// Two hours on, idle users make room before anyone recent goes.
	now = now.Add(2 * time.Hour)
	h.Add(ev("late", "x"))
	for i := range MaxUsers / 2 {
		now = now.Add(time.Millisecond)
		h.Add(ev("fresh"+strconv.Itoa(i), "x"))
	}
	if h.Recent("late") == nil {
		t.Fatal("a recent user went before idle ones")
	}
	if n := h.Size(); n > MaxUsers/2+2+len(h.shards) {
		t.Fatalf("%d users: idle ones were kept", n)
	}
}

// TestHubEvictsATenth: users all seen at the same moment, as in a burst,
// lose a tenth of a shard when it fills, not all of it.
func TestHubEvictsATenth(t *testing.T) {
	h := NewHub()
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }
	for i := range MaxUsers + MaxUsers/4 {
		h.Add(ev("u"+strconv.Itoa(i), "x"))
	}
	if n := h.Size(); n < MaxUsers*8/10 || n > MaxUsers {
		t.Fatalf("%d users kept of %d, max %d", n, MaxUsers+MaxUsers/4, MaxUsers)
	}
}

func BenchmarkHubAdd(b *testing.B) {
	h := NewHub()
	users := make([]string, 1000)
	for i := range users {
		users[i] = "user-" + strconv.Itoa(i)
	}
	e := ev("", "events.create")
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			e := e
			e.User = users[i%len(users)]
			h.Add(e)
			i++
		}
	})
}
